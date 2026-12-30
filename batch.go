package guanchao

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// ErrBatchStopped 表示同一在线来源先前已拒权、限流或额度不足，当前项没有分派。
var ErrBatchStopped = errors.New("guanchao: batch stopped before dispatch")

// BatchItem 按输入位置保留一个请求的结果、续点和独立错误。请求和续点由调用方私下保存。
// Result 只含可确认的记录。Pending 保留失败页的证据，不能与续取后的结果重复合入。
// 当请求在校验或准入阶段被拒绝，没有可用的来源结果时，Result 为零值，应先检查 Err。
type BatchItem[Q, T any] struct {
	Request    Q `json:"-"`
	Result     model.Result[T]
	Pending    *model.Result[T] `json:",omitempty"`
	Checkpoint Checkpoint       `json:"-"`
	Err        error            `json:"-"`
}

// String 只显示数量和失败标记。
func (b BatchItem[Q, T]) String() string {
	return fmt.Sprintf("batch item(records=%d, failed=%t)", len(b.Result.Records), b.Err != nil)
}

// GoString 防止 %#v 打印业务请求和私有续点。
func (b BatchItem[Q, T]) GoString() string { return b.String() }

// QueryBatch 按输入顺序独立读取各项，单项记录按业务键升序排列。
// 在线来源拒权、限流或额度不足时停止后续分派。未发送项保留请求，Err 匹配 ErrBatchStopped
// 和停止分类。单项未覆盖不阻断其他请求，任务取消后未发送项仍按位置报告取消。
func QueryBatch[Q, T any](ctx context.Context, c *Client, ep *Endpoint[Q, T], selection Selection, queries []Q, plan Pagination[Q, T]) ([]BatchItem[Q, T], error) {
	items := make([]BatchItem[Q, T], len(queries))
	var causes []error
	var stop error
	for i, q := range queries {
		item := &items[i]
		item.Request = q
		if stop != nil {
			item.Err = stop
			if err := ctx.Err(); err != nil {
				item.Err = errors.Join(stop, queryError(err))
			}
			causes = append(causes, item.Err)
			continue
		}
		stream, err := Stream(ctx, c, ep, selection, q, plan, Checkpoint{}, func(page model.Result[T], _ Checkpoint) error {
			appendPage(&item.Result, page)
			return nil
		})
		item.Checkpoint, item.Err = stream.Checkpoint, err
		if stream.Pending != nil {
			item.Pending = stream.Pending
			failed := *stream.Pending
			failed.Records = nil
			appendPage(&item.Result, failed)
		}
		if err != nil {
			causes = append(causes, err)
			if selection.Method == model.MethodOnline {
				stop = onlineBatchStop(err)
			}
		}
		if item.Checkpoint.pos.Binding == "" {
			continue
		}
		item.finish(selection)
		slices.SortStableFunc(item.Result.Records, func(a, b model.Record[T]) int {
			return strings.Compare(plan.Key(a.Value), plan.Key(b.Value))
		})
	}
	if len(causes) > 0 && len(causes) < len(items) {
		causes = append(causes, model.ErrPartial)
	}
	return items, errors.Join(causes...)
}

// 仅转交共享的限制分类。前一项的 HTTP 状态和失败范围不属于未发出的请求。
func onlineBatchStop(err error) error {
	for _, kind := range []model.ErrorKind{model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota} {
		if errors.Is(err, kind) {
			return model.NewError(kind, ErrBatchStopped)
		}
	}
	return nil
}

func appendPage[T any](out *model.Result[T], page model.Result[T]) {
	if out.Meta.Source == "" {
		out.Meta = page.Meta
	}
	meta := page.Meta
	for _, record := range page.Records {
		if record.Meta == nil {
			record.Meta = &meta
		}
		out.Records = append(out.Records, record)
	}
	out.Failures = append(out.Failures, page.Failures...)
	out.Completeness = page.Completeness
}

func (item *BatchItem[Q, T]) finish(selection Selection) {
	r := &item.Result
	p := item.Checkpoint.Progress()
	if r.Meta.Source == "" {
		origin := model.OriginRaw
		if selection.Method == model.MethodCompute {
			origin = model.OriginDerived
		}
		r.Meta = model.Provenance{Source: selection.Source, Method: selection.Method, Origin: origin, Precision: model.PrecisionUnknown}
	}
	scope := item.Checkpoint.pos.Coverage
	r.Meta.Coverage = Scope{Market: scope.Market, Dates: scope.Dates, Times: scope.Times}.clone().coverage()
	if item.Err == nil {
		return
	}
	if r.Completeness == model.NotCovered && p.Pages == 0 {
		return
	}
	if len(r.Failures) == 0 {
		r.Failures = []model.Failure{{Coverage: *p.Remaining, Err: queryError(item.Err)}}
	}
	if p.Pages > 0 || r.Completeness == model.Partial {
		r.Completeness = model.Partial
	} else {
		r.Completeness = model.Failed
	}
}
