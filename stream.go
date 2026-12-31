package guanchao

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Pagination 定义业务唯一键和可选的日期窗口。Key 必须区分独立事件和修订版本。
// Days 为正时 Window 应从原请求生成指定日期闭区间的副本，其他业务条件保持不变。
// Version 用于绑定业务键规则、快照约定或未出现在请求 JSON 中的查询条件。
type Pagination[Q, T any] struct {
	Key     func(T) string
	Days    int
	Window  func(Q, model.DateRange) Q
	Version string
}

// StreamResult 返回最后确认的续点。Pending 是来源明确标注不完整的未提交页。
// Pending 中的数据没有交给消费回调，恢复时应从原位置重新读取。
type StreamResult[T any] struct {
	Checkpoint Checkpoint
	Pending    *model.Result[T]
}

// Stream 逐页读取并按业务键去重。consume 成功后才提交该页，调用方可将记录和传入的
// 候选续点原子保存。回调失败时返回上一次已确认的位置。没有全局增量状态。
func Stream[Q, T any](ctx context.Context, c *Client, ep *Endpoint[Q, T], selection Selection, q Q, plan Pagination[Q, T],
	from Checkpoint, consume func(model.Result[T], Checkpoint) error) (StreamResult[T], error) {
	out := StreamResult[T]{Checkpoint: from}
	if err := ctx.Err(); err != nil {
		return out, queryError(err)
	}
	if consume == nil || plan.Key == nil || plan.Days < 0 || (plan.Days == 0) != (plan.Window == nil) {
		return out, model.ErrInvalidRequest
	}
	p, scope, err := resolve(c, ep, selection, q)
	if err != nil {
		return out, err
	}
	if plan.Days != 0 && scope.Dates == nil {
		return out, model.ErrInvalidRequest
	}
	encoded, err := json.Marshal(struct {
		Endpoint  string
		Selection Selection
		Scope     Scope
		Request   Q
		Days      int
		Version   string
	}{ep.def.name, selection, scope, q, plan.Days, plan.Version})
	if err != nil {
		return out, model.ErrInvalidRequest
	}
	binding := digest(encoded)
	if from.pos.Binding == "" {
		pos := position{Binding: binding, Source: selection.Source, Method: selection.Method, Coverage: scope.coverage()}
		if scope.Dates != nil {
			pos.Start = scope.Dates.Start
		}
		from.pos = pos
		out.Checkpoint = from
	} else if from.pos.Binding != binding {
		return out, model.NewError(model.ErrInvalidRequest, ErrCursor)
	}
	index := resumeIndex(from)
	for !out.Checkpoint.pos.Done {
		err := readWindow(ctx, c, ep, selection, p, scope, q, plan, &out, index, consume)
		if err != nil {
			if out.Checkpoint.pos.Pages > 0 {
				return out, errors.Join(model.ErrPartial, err)
			}
			return out, err
		}
	}
	return out, nil
}

func readWindow[Q, T any](ctx context.Context, c *Client, ep *Endpoint[Q, T], selection Selection, p Provider[Q, T],
	scope Scope, q Q, plan Pagination[Q, T], out *StreamResult[T], index *pageIndex, consume func(model.Result[T], Checkpoint) error) error {
	var nextStart model.Date
	var windowQuery string
	if plan.Days > 0 {
		start := out.Checkpoint.pos.Start
		end, err := start.AddDays(plan.Days - 1)
		if err != nil || end > scope.Dates.End {
			end = scope.Dates.End
		}
		if end < scope.Dates.End {
			nextStart, err = end.AddDays(1)
			if err != nil {
				return model.ErrInvalidRequest
			}
		}
		window := model.DateRange{Start: start, End: end}
		q = plan.Window(q, window)
		scope.Dates = &window
		provider, actual, err := resolve(c, ep, selection, q)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(scope, actual) {
			return model.ErrInvalidRequest
		}
		// 代码、版本等条件未必体现在 Scope 中，恢复窗口内游标时还要核对实际分派的请求。
		data, err := json.Marshal(q)
		if err != nil {
			return model.ErrInvalidRequest
		}
		windowQuery = digest(data)
		if previous := out.Checkpoint.pos.WindowQuery; previous != "" && previous != windowQuery {
			return model.NewError(model.ErrInvalidRequest, ErrCursor)
		}
		p = provider
	}
	for {
		current := out.Checkpoint
		page, err := fetch(ctx, c, p, selection, scope, q, string(current.pos.Cursor), current.pos.Pages-index.startPage)
		if err != nil && page.Result.Completeness == "" {
			return err
		}
		if current.pos.Pages > 0 && digest([]byte(page.Info.Snapshot)) != current.pos.Snapshot {
			return errors.Join(err, model.NewError(model.ErrProtocol, ErrSnapshotChanged))
		}
		added, filterErr := filterPage(ctx, page.Result.Records, plan.Key, index.keys)
		if filterErr != nil {
			return errors.Join(err, filterErr)
		}
		page.Result.Records = added.records
		if err != nil {
			out.Pending = &page.Result
			return err
		}
		next, err := current.advance(page.Info, page.Next, added.page, index, nextStart)
		if err != nil {
			if errors.Is(err, ErrTruncated) {
				markTruncated(&page.Result)
				out.Pending = &page.Result
				return page.Result.Err()
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return queryError(err)
		}
		if page.Next != "" {
			next.pos.WindowQuery = windowQuery
		}
		if err := consume(page.Result, next); err != nil {
			return queryError(err)
		}
		out.Checkpoint = next
		if next.pos.Done {
			return nil
		}
		index.add(next.history.page)
		if page.Next == "" {
			clear(index.cursors)
			return nil
		}
	}
}

type pageIndex struct {
	startPage int // 本次调用之前已确认的总页数。
	keys      map[string]string
	cursors   map[string]bool
	pages     map[string]bool
}

func resumeIndex(c Checkpoint) *pageIndex {
	index := &pageIndex{startPage: c.pos.Pages, keys: make(map[string]string), cursors: make(map[string]bool), pages: make(map[string]bool)}
	for h := c.history; h != nil; h = h.previous {
		page := h.page
		if page.Window != c.pos.Window {
			page.Cursor = ""
		}
		index.add(page)
	}
	return index
}

func (i *pageIndex) add(page pageDigest) {
	maps.Copy(i.keys, page.Keys)
	if page.Cursor != "" {
		i.cursors[page.Cursor] = true
	}
	if page.Signature != "" {
		i.pages[page.Signature] = true
	}
}

type filteredPage[T any] struct {
	records []model.Record[T]
	page    pageDigest
}

func filterPage[T any](ctx context.Context, rows []model.Record[T], key func(T) string, seen map[string]string) (filteredPage[T], error) {
	var out filteredPage[T]
	out.page.Keys = make(map[string]string)
	keys := make([]string, 0, len(rows))
	for _, record := range rows {
		if err := ctx.Err(); err != nil {
			return out, queryError(err)
		}
		name := key(record.Value)
		content, err := json.Marshal(record.Value)
		if name == "" || err != nil {
			return out, model.ErrData
		}
		k, value := digest([]byte(name)), digest(content)
		keys = append(keys, k)
		previous, ok := seen[k]
		if !ok {
			previous, ok = out.page.Keys[k]
		}
		if ok {
			if previous != value {
				return out, model.NewError(model.ErrData, ErrKeyConflict)
			}
			continue
		}
		out.page.Keys[k] = value
		out.records = append(out.records, record)
	}
	if len(keys) > 0 {
		slices.Sort(keys)
		data, _ := json.Marshal(slices.Compact(keys))
		out.page.Signature = digest(data)
	}
	return out, nil
}

func (c Checkpoint) advance(info PageInfo, next string, entry pageDigest, index *pageIndex, nextStart model.Date) (Checkpoint, error) {
	p := c.pos
	entry.Window = p.Window
	if next != "" {
		entry.Cursor = digest([]byte(next))
		if index.cursors[entry.Cursor] {
			return c, model.NewError(model.ErrProtocol, ErrCursor)
		}
	}
	if index.pages[entry.Signature] {
		return c, model.NewError(model.ErrProtocol, ErrRepeatedPage)
	}
	if info.Total != nil {
		total := *info.Total
		if p.Total != nil && *p.Total != total {
			return c, model.NewError(model.ErrProtocol, ErrSnapshotChanged)
		}
		p.Total = &total
	}
	p.WindowRecords += len(entry.Keys)
	if p.Total != nil {
		if p.WindowRecords > *p.Total {
			return c, model.ErrProtocol
		}
		if next == "" && p.WindowRecords < *p.Total {
			return c, model.NewError(model.ErrNotCovered, ErrTruncated)
		}
	}
	p.Snapshot = digest([]byte(info.Snapshot))
	p.Cursor = []byte(next)
	p.Pages++
	p.Records += len(entry.Keys)
	if next == "" {
		p.WindowQuery = ""
		if nextStart == "" {
			p.Done = true
			// 完整消费后无需在续点中继续保留每个业务键的摘要。
			return Checkpoint{pos: p}, nil
		} else {
			p.Start = nextStart
			p.Window++
			p.Total = nil
			p.WindowRecords = 0
		}
	}
	return Checkpoint{pos: p, history: &pageHistory{previous: c.history, page: entry}}, nil
}
