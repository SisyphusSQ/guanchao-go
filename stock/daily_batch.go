package stock

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// SplitDaily 按后续各段的首日切分查询，边界必须在原区间内严格递增且晚于原首日。
// 分段连续且互不重叠，保留 Expected 的未核实与明确为空之别。降序查询先返回较晚的段。
func SplitDaily(q DailyRequest, starts ...model.Date) ([]DailyRequest, error) {
	if _, err := dailyScope(q); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	parts := make([]DailyRequest, len(starts)+1)
	for i := range parts {
		part := q
		if i > 0 {
			part.Dates.Start = starts[i-1]
		}
		if i < len(starts) {
			d := starts[i]
			if d <= part.Dates.Start || d > q.Dates.End {
				return nil, model.ErrInvalidRequest
			}
			end, err := d.AddDays(-1)
			if err != nil {
				return nil, model.NewError(model.ErrInvalidRequest, err)
			}
			part.Dates.End = end
		}
		if q.Expected != nil {
			part.Expected = []model.Date{}
		}
		parts[i] = part
	}
	for _, d := range q.Expected {
		i, exact := slices.BinarySearch(starts, d)
		if exact {
			i++
		}
		parts[i].Expected = append(parts[i].Expected, d)
	}
	if q.Order == Descending {
		slices.Reverse(parts)
	}
	return parts, nil
}

// DailyBatchItem 保留一个输入位置的原请求、归一结果和独立错误。
// Skipped 表示批次已停止，未再调用 QueryDaily，此时 Err 只标识停止原因。
type DailyBatchItem struct {
	Request DailyRequest `json:"-"`
	Daily   DailyResult
	Skipped bool
	Err     error `json:"-"`
}

// String 仅列条数和处理状态。
func (v DailyBatchItem) String() string {
	return fmt.Sprintf("daily(records=%d, skipped=%t, failed=%t)", len(v.Daily.Result.Records), v.Skipped, v.Err != nil)
}

// GoString 避免展开请求和原始行情。
func (v DailyBatchItem) GoString() string { return v.String() }

// QueryDailyBatch 按输入顺序对同一来源逐项调用 QueryDaily。可传入多只股票或同一股票的多个区间。
// 不合并重叠区间，不补缺口，不切换来源。拒权、限流、额度不足或取消后停止整个批次。
// 个别标的未覆盖不阻断后续项。返回错误时仍须逐项检查可用记录和失败范围。
func QueryDailyBatch(ctx context.Context, c *guanchao.Client, selection guanchao.Selection, queries []DailyRequest) ([]DailyBatchItem, error) {
	items := make([]DailyBatchItem, len(queries))
	var causes []error
	var stop error
	var succeeded bool
	for i, q := range queries {
		item := &items[i]
		item.Request = q
		if stop != nil {
			item.Skipped, item.Err = true, stop
			continue
		}
		item.Daily, item.Err = QueryDaily(ctx, c, selection, q)
		if item.Err == nil {
			succeeded = true
			continue
		}
		causes = append(causes, item.Err)
		for _, kind := range []model.ErrorKind{model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota, model.ErrCanceled} {
			if errors.Is(item.Err, kind) {
				stop = kind
				break
			}
		}
		if stop == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			stop = model.ErrTimeout
		}
	}
	if succeeded && len(causes) != 0 {
		causes = append(causes, model.ErrPartial)
	}
	return items, errors.Join(causes...)
}
