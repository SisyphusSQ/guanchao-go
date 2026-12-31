package guanchao

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Page 是一次取页结果。Result 的完整性仅描述本页，Next 非空时即使本页没有记录也必须续取。
// Next 是来源私有游标，应与同一来源和查询配对使用，不能写入公开诊断。
type Page[T any] struct {
	Result model.Result[T]
	Next   string   `json:"-"`
	Info   PageInfo `json:"-"`
}

// String 只给出页摘要，不展开可能带有签名的游标或业务载荷。
func (p Page[T]) String() string {
	return fmt.Sprintf("page(records=%d, failures=%d, more=%t)", len(p.Result.Records), len(p.Result.Failures), p.Next != "")
}

// GoString 使 %#v 同样只显示页摘要。
func (p Page[T]) GoString() string { return p.String() }

// QueryPage 校验实际请求和来源后读取一页。首个 cursor 传空字符串。
// 部分成功时同时返回可用记录和可通过 errors.Is 判断的错误。
func QueryPage[Q, T any](ctx context.Context, c *Client, ep *Endpoint[Q, T], selection Selection, q Q, cursor string) (Page[T], error) {
	if err := ctx.Err(); err != nil {
		return Page[T]{}, queryError(err)
	}
	p, scope, err := resolve(c, ep, selection, q)
	if err != nil {
		return Page[T]{}, err
	}
	return fetch(ctx, c, p, selection, scope, q, cursor, 0)
}

// Query 从第一页开始读取直到 Next 为空。续取中断时保留已经取得的记录并返回 ErrPartial。
// 本层不按日期或值去重，独立事件即使同日同值也可分别存在。
func Query[Q, T any](ctx context.Context, c *Client, ep *Endpoint[Q, T], selection Selection, q Q) (model.Result[T], error) {
	r, _, err := QueryWithTotal(ctx, c, ep, selection, q)
	return r, err
}

// QueryWithTotal 按 Query 的规则读取原始页，完整成功时另返回来源声明的唯一业务键总数副本。
// 未声明总数或查询不完整时总数为 nil。原始页可能重叠，调用方需按业务键去重后再核对总数。
func QueryWithTotal[Q, T any](ctx context.Context, c *Client, ep *Endpoint[Q, T], selection Selection, q Q) (model.Result[T], *int, error) {
	if err := ctx.Err(); err != nil {
		return model.Result[T]{}, nil, queryError(err)
	}
	p, scope, err := resolve(c, ep, selection, q)
	if err != nil {
		return model.Result[T]{}, nil, err
	}
	return queryResolved(ctx, c, p, selection, scope, q, nil)
}

// inspect 在聚合前读取成功页的原始出处。空页合并后没有记录可以承载自己的元数据。
func queryResolved[Q, T any](ctx context.Context, c *Client, p Provider[Q, T], selection Selection, scope Scope, q Q,
	inspect func(model.Result[T])) (model.Result[T], *int, error) {
	page, err := fetch(ctx, c, p, selection, scope, q, "", 0)
	if err != nil {
		return page.Result, nil, err
	}
	if inspect != nil {
		inspect(page.Result)
	}

	out := page.Result
	snapshot := page.Info.Snapshot
	total := -1
	if page.Info.Total != nil {
		total = *page.Info.Total
	}
	if page.Next != "" {
		out.Records = slices.Clone(out.Records)
	}
	seen := make(map[string]bool)
	for page.Next != "" {
		cursor := page.Next
		seen[cursor] = true
		page, err = fetch(ctx, c, p, selection, scope, q, cursor, len(seen))
		if page.Result.Completeness == "" || page.Result.Completeness == model.NotCovered {
			return interrupted(out, scope, err)
		}
		if err == nil && seen[page.Next] {
			// 游标没有向前推进，不能把可能重放的当前页合入已有记录。
			return interrupted(out, scope, model.NewError(model.ErrProtocol, ErrCursor))
		}
		if page.Info.Snapshot != snapshot || (page.Info.Total != nil && total >= 0 && *page.Info.Total != total) {
			return interrupted(out, scope, errors.Join(model.NewError(model.ErrProtocol, ErrSnapshotChanged), err))
		}
		if page.Info.Total != nil {
			total = *page.Info.Total
		}
		if err == nil && inspect != nil {
			inspect(page.Result)
		}
		// 后续页的采集时刻、延迟等证据可能变化，不能误继承第一页出处。
		meta := page.Result.Meta
		for _, record := range page.Result.Records {
			if record.Meta == nil {
				record.Meta = &meta
			}
			out.Records = append(out.Records, record)
		}
		if err != nil {
			out.Completeness = model.Partial
			out.Failures = page.Result.Failures
			return out, nil, errors.Join(model.ErrPartial, err)
		}
	}
	// 原始查询不推断业务身份。总行数小于唯一记录总数时一定未取完。
	if len(out.Records) < total {
		markTruncated(&out)
		return out, nil, out.Err()
	}
	if total < 0 {
		return out, nil, nil
	}
	return out, &total, nil
}

func interrupted[T any](out model.Result[T], scope Scope, cause error) (model.Result[T], *int, error) {
	out.Completeness = model.Partial
	// 没有更细的上游证据时，整个请求范围仍待确认，不能由已收记录推断缺口边界。
	out.Failures = []model.Failure{{Coverage: scope.coverage(), Err: queryError(cause)}}
	return out, nil, out.Err()
}

func fetch[Q, T any](ctx context.Context, c *Client, p Provider[Q, T], selection Selection, scope Scope, q Q, cursor string, used int) (Page[T], error) {
	if err := ctx.Err(); err != nil {
		return Page[T]{}, queryError(err)
	}
	if c.pageLimit != 0 && uint(used) >= c.pageLimit {
		return Page[T]{}, model.NewError(model.ErrNotCovered, ErrPageLimit)
	}
	ctx, release := c.httpContext(ctx, selection)
	defer release()
	page, err := p.FetchPage(ctx, q, cursor)
	r := page.Result
	if err != nil && r.Completeness == "" {
		return Page[T]{}, queryError(err)
	}
	if invalid := r.Validate(); invalid != nil {
		return Page[T]{}, rejectedPage(r, invalid, err)
	}
	if !matchesRequest(r, selection, scope) {
		return Page[T]{}, rejectedPage(r, model.ErrInvalidResult, err)
	}
	if r.Completeness == model.Complete {
		if err != nil {
			return Page[T]{}, model.NewError(model.ErrProtocol, err)
		}
		return pageBoundary(page, cursor)
	}
	if r.Completeness == model.Partial && page.truncated() {
		page.Next = ""
		markTruncated(&page.Result)
	}
	if err != nil {
		return page, errors.Join(page.Result.Err(), queryError(err))
	}
	return page, page.Result.Err()
}

// 即使页本身不能采用，也必须保留拒权、限流和取消等终止原因，防止继续分派。
func rejectedPage[T any](r model.Result[T], invalid, err error) error {
	causes := []error{invalid}
	if err != nil {
		causes = append(causes, queryError(err))
	}
	for _, f := range r.Failures {
		if f.Err != nil {
			causes = append(causes, f.Err)
		}
	}
	return model.NewError(model.ErrProtocol, errors.Join(causes...))
}

func matchesRequest[T any](result model.Result[T], selection Selection, scope Scope) bool {
	requested := scope.coverage()
	matches := func(meta model.Provenance) bool {
		return meta.Source == selection.Source && meta.Method == selection.Method && covers(requested, meta.Coverage)
	}
	if !matches(result.Meta) {
		return false
	}
	// 全量和逐页请求使用同一个查询范围。声明成功时，不能用已截短的覆盖区间冒充完整查询。
	if result.Completeness == model.Complete && (scope.Dates != nil || scope.Times != nil) &&
		!covers(result.Meta.Coverage, requested) {
		return false
	}
	for i := range result.Records {
		if meta := result.Records[i].Meta; meta != nil && !matches(*meta) {
			return false
		}
	}
	for _, f := range result.Failures {
		if !covers(requested, f.Coverage) {
			return false
		}
		if id := f.Instrument; id != nil && ((scope.Asset != "" && id.Asset != scope.Asset) ||
			(scope.Venue != "" && id.Venue != scope.Venue)) {
			return false
		}
	}
	return true
}

// queryError 保存原始判断能力，避免来源错误携带的请求地址和响应进入公共错误文本。
func queryError(err error) *model.QueryError {
	var kind model.ErrorKind
	var classified *model.QueryError
	switch {
	case errors.Is(err, context.Canceled):
		kind = model.ErrCanceled
	case errors.Is(err, context.DeadlineExceeded):
		kind = model.ErrTimeout
	case errors.As(err, &classified) && classified != nil:
		kind = classified.Kind
	case !errors.As(err, &kind):
		kind = model.ErrData
	}
	return model.NewError(kind, err)
}
