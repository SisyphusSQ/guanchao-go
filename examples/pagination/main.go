// 通过本地合成快照演示调用方原子保存消费结果和续点、恢复读取、处理批量拒权。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const source = "example-ledger"

func describe(id model.InstrumentID) (guanchao.Scope, error) {
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "event"}, id.Validate()
}

// 同一证券的事件编号和修订号共同构成业务键。
type event struct {
	ID       string
	Revision int
}

func key(row event) string { return fmt.Sprintf("%s/%d", row.ID, row.Revision) }

type ledger struct{}

func (ledger) FetchPage(_ context.Context, id model.InstrumentID, cursor string) (guanchao.Page[event], error) {
	var page guanchao.Page[event]
	if id.Code != "000001" {
		return page, model.ErrUnauthorized
	}
	n, err := guanchao.PageNumber(cursor)
	if err != nil {
		return page, err
	}
	rows := []event{{"B", 1}, {"A", 1}}
	switch n {
	case 1:
	case 2:
		rows = []event{{"B", 1}, {"A", 2}}
	default:
		return page, guanchao.ErrCursor
	}
	total := 3
	page.Info = guanchao.PageInfo{Number: n, More: n < 2, Total: &total, Snapshot: "example-v1"}
	page.Result.Meta = model.Provenance{Source: source, Method: model.MethodCustom,
		Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: id.Market}}
	page.Result.Completeness = model.Complete
	for _, row := range rows {
		page.Result.Records = append(page.Result.Records, model.Record[event]{Value: row})
	}
	return page, nil
}

// 应用自己保管记录与私有续点。这个小示例在同目录替换文件，生产中可改用存储事务。
type store struct {
	Rows     []event
	Position []byte
}

func (s *store) commit(path string, page model.Result[event], next guanchao.Checkpoint) error {
	candidate := *s
	for _, row := range page.Records {
		candidate.Rows = append(candidate.Rows, row.Value)
	}
	data, err := next.MarshalBinary()
	if err != nil {
		return err
	}
	candidate.Position = data
	raw, err := json.Marshal(candidate)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", raw, 0600); err != nil {
		return err
	}
	if err := os.Rename(path+".new", path); err != nil {
		return err
	}
	*s = candidate
	return nil
}

func run() error {
	dir, err := os.MkdirTemp("", "guanchao-pages-")
	if err != nil {
		return errors.New("无法创建分页示例的临时目录")
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "local.json")
	client := guanchao.NewClient()
	ep := guanchao.NewEndpoint[model.InstrumentID, event]("example.events", describe)
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
	scope, err := describe(id)
	if err != nil {
		return err
	}
	selection := guanchao.Selection{Source: source, Method: model.MethodCustom}
	if err := guanchao.Register(client, ep, source, selection.Method, []guanchao.Scope{scope}, ledger{}); err != nil {
		return err
	}
	plan := guanchao.Pagination[model.InstrumentID, event]{Key: key, Version: "event-id-and-revision-v1"}
	var first store
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err = guanchao.Stream(ctx, client, ep, selection, id, plan, guanchao.Checkpoint{}, func(page model.Result[event], next guanchao.Checkpoint) error {
		if err := first.commit(path, page, next); err != nil {
			return err
		}
		cancel() // 模拟在第一页提交完成后停止。
		return nil
	})
	if !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrPartial) {
		return fmt.Errorf("未能在首个确认位置停止: %w", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return errors.New("无法读取已保存的分页记录和续点")
	}
	var recovered store
	if err := json.Unmarshal(data, &recovered); err != nil {
		return err
	}
	var from guanchao.Checkpoint
	if err := from.UnmarshalBinary(recovered.Position); err != nil {
		return err
	}
	result, err := guanchao.Stream(context.Background(), client, ep, selection, id, plan, from, func(page model.Result[event], next guanchao.Checkpoint) error {
		return recovered.commit(path, page, next)
	})
	if err != nil {
		return err
	}
	fmt.Printf("恢复后共 %d 页，%d 条记录\n", result.Checkpoint.Progress().Pages, len(recovered.Rows))

	denied := id
	denied.Code = "000002"
	items, err := guanchao.QueryBatch(context.Background(), client, ep, selection, []model.InstrumentID{id, denied}, plan)
	if !errors.Is(err, model.ErrPartial) || items[0].Err != nil || !errors.Is(items[1].Err, model.ErrUnauthorized) {
		return errors.New("批量结果与合成来源不符")
	}
	fmt.Printf("第一项 %d 条记录，第二项拒权\n", len(items[0].Result.Records))
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
