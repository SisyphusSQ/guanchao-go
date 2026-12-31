package stock

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// HistoricalDailyRequest 按沪深北股票的稳定身份查询，不能用今天的代码代替。
// Days 严格递增，仅填要核实的边界日及在有效交易期内确实应有行情的日期。
// AsOf 是身份和上市阶段的信息截止点。查询日必须早于该时刻的上海日期。
type HistoricalDailyRequest struct {
	Scope security.Scope
	ID    security.ID
	Days  []model.Date
	AsOf  time.Time
}

// HistoricalDailyResult 的 States 与请求日期一一对应。Quotes 仅包含已确认身份且
// 当日处于上市或退市整理期的查询段。以 Request.Dates 与 States 的日期关联。
// 单段缺报、重复、冲突、版本和采集时刻见 DailyBatchItem，行情可能为事后修订版。
type HistoricalDailyResult struct {
	States []model.Result[security.HistoricalStock]
	Quotes []DailyBatchItem
}

// QueryHistoricalDaily 逐日核对上市阶段和当时的证券身份，再按日期和证券切分日线查询。
// 仅合并同一证券相邻的自然日，绝不跨过未核实的日期。停牌、节假日须由调用方另行核实。
// 名称缺失不抹掉已确认的身份。身份或行情部分失败时同时返回有效结果和错误。
func QueryHistoricalDaily(ctx context.Context, c *guanchao.Client, selection guanchao.Selection, h *security.History, d *security.Directory, q HistoricalDailyRequest) (HistoricalDailyResult, error) {
	var out HistoricalDailyResult
	if c == nil || len(q.Days) == 0 || q.Scope.Market != model.MarketCN {
		return out, model.ErrInvalidRequest
	}
	switch q.Scope.Venue {
	case model.VenueXSHG, model.VenueXSHE, model.VenueBJSE:
	default:
		return out, model.ErrUnsupported
	}
	local, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	if err != nil || q.AsOf.IsZero() {
		return out, model.ErrInvalidRequest
	}
	var requests []DailyRequest
	var failures []error
	var available bool
	for i, day := range q.Days {
		if i > 0 && day <= q.Days[i-1] || day >= local {
			return HistoricalDailyResult{}, model.ErrInvalidRequest
		}
		state, err := h.StockAt(ctx, d, security.HistoryQuery{Scope: q.Scope, ID: q.ID, Day: day, AsOf: q.AsOf})
		if err != nil {
			if state.Completeness == "" {
				return HistoricalDailyResult{}, err
			}
			failures = append(failures, err)
		}
		out.States = append(out.States, state)
		if len(state.Records) == 0 {
			continue
		}
		available = true
		v := state.Records[0].Value
		if v.Identity == nil || v.Listing == nil || (v.Listing.Value != security.Listed && v.Listing.Value != security.DelistingPeriod) {
			continue
		}
		id := v.Identity.Instrument
		if n := len(requests); n > 0 && requests[n-1].ID == id {
			last := &requests[n-1]
			if next, err := last.Dates.End.AddDays(1); err == nil && next == day {
				last.Dates.End = day
				last.Expected = append(last.Expected, day)
				continue
			}
		}
		requests = append(requests, DailyRequest{ID: id, Dates: model.DateRange{Start: day, End: day}, Expected: []model.Date{day}})
	}
	out.Quotes, err = QueryDailyBatch(ctx, c, selection, requests)
	if err != nil {
		failures = append(failures, err)
	}
	if available && len(failures) > 0 {
		failures = append(failures, model.ErrPartial)
	}
	return out, errors.Join(failures...)
}
