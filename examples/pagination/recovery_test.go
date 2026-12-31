package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 受控的增量源。第二页为空但有后续，第三页首次只返回了部分变更。
type changes struct {
	name     string
	requests []string
	repaired bool
}

func (p *changes) FetchPage(_ context.Context, id model.InstrumentID, cursor string) (guanchao.Page[event], error) {
	var page guanchao.Page[event]
	p.requests = append(p.requests, cursor)
	if id.Code == "000002" {
		return page, model.ErrUnauthorized
	}
	page.Result.Meta = model.Provenance{Source: p.name, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: id.Market}}
	page.Result.Completeness = model.Complete
	page.Info.Snapshot = "cut-1"
	rows := []event{}
	switch cursor {
	case "":
		page.Next = "p2"
		rows = []event{{"A", 1}}
	case "p2":
		page.Next = "p3"
	case "p3":
		rows = []event{{"A", 1}, {"A", 2}}
		if !p.repaired {
			page.Info.Truncated = true
		} else {
			rows = append(rows, event{"B", 1})
		}
	default:
		return guanchao.Page[event]{}, guanchao.ErrCursor
	}
	for _, r := range rows {
		page.Result.Records = append(page.Result.Records, model.Record[event]{Value: r})
	}
	return page, nil
}

// 一个批次可以同时包含拒权项和有续点的截断项。只续取后者。
func TestResumeBatchItem(t *testing.T) {
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
	denied := id
	denied.Code = "000002"
	scope, _ := describe(id)
	client := guanchao.NewClient(guanchao.WithPageLimit(3))
	ep := guanchao.NewEndpoint[model.InstrumentID, event]("example.changes", describe)
	primary, other := &changes{name: "a"}, &changes{name: "b"}
	for _, p := range []*changes{primary, other} {
		if err := guanchao.Register(client, ep, p.name, model.MethodCustom, []guanchao.Scope{scope}, p); err != nil {
			t.Fatal(err)
		}
	}
	sel := guanchao.Selection{Source: primary.name, Method: model.MethodCustom}
	plan := guanchao.Pagination[model.InstrumentID, event]{Key: key, Version: "entitlement-A/events-v1"}
	items, err := guanchao.QueryBatch(t.Context(), client, ep, sel, []model.InstrumentID{id, denied}, plan)
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(items[1].Err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	item := items[0]
	if item.Pending == nil || len(item.Pending.Records) != 1 || len(item.Result.Records) != 1 || item.Checkpoint.Progress().Pages != 2 {
		t.Fatal(item)
	}
	// 保存已确认记录和续点，不能将 Pending 也写入已确认结果。
	saved, err := item.Checkpoint.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	rows := []event{item.Result.Records[0].Value}
	var from guanchao.Checkpoint
	if err := from.UnmarshalBinary(saved); err != nil {
		t.Fatal(err)
	}
	consume := func(page model.Result[event], next guanchao.Checkpoint) error {
		for _, r := range page.Records {
			rows = append(rows, r.Value)
		}
		return nil
	}
	wrong := sel
	wrong.Source = other.name
	if _, err := guanchao.Stream(t.Context(), client, ep, wrong, item.Request, plan, from, consume); !errors.Is(err, guanchao.ErrCursor) || len(other.requests) != 0 {
		t.Fatal(err)
	}
	primary.repaired = true
	result, err := guanchao.Stream(t.Context(), client, ep, sel, item.Request, plan, from, consume)
	if err != nil || !result.Checkpoint.Progress().Done {
		t.Fatal(err)
	}
	if !slices.Equal(rows, []event{{"A", 1}, {"A", 2}, {"B", 1}}) {
		t.Fatal(rows)
	}
	if !slices.Equal(primary.requests, []string{"", "p2", "p3", "", "p3"}) {
		t.Fatal("重复读取已确认页或跳过未提交页")
	}
}
