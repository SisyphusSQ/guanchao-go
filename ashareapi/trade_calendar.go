package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/model"
)

const (
	// TradeCalendar 仅含 A 股统一日期级开休市，不代表某个交易所的交易时段。
	TradeCalendar     Product = "trade_calendar"
	tradeCalendarPath         = "trade-calendar"
)

// TradeDate 保留来源日历的原报。Open 不证明实际开市、个股可交易或临时变更。
// ServiceAge 为来源报告的缓存年龄，不能用作公告或交易时刻。
type TradeDate struct {
	Date                   model.Date
	Open                   bool
	Zone, Upstream         string
	ServiceStale, Degraded bool
	ServiceAge, RetryAfter *time.Duration
	Reason                 string
}

var tradeCalendarEndpoint = guanchao.NewEndpoint[model.DateRange, TradeDate]("calendar.trade_dates", tradeDateScope)

// TradeCalendarEndpoint 返回 A 股统一日历端点。一次查询最多 30 个连续公历日，含首尾。
// 现有原报没有版本公开时点，不能按历史截止点回放。
func TradeCalendarEndpoint() *guanchao.Endpoint[model.DateRange, TradeDate] {
	ep := *tradeCalendarEndpoint
	return &ep
}

func tradeDateScope(r model.DateRange) (guanchao.Scope, error) {
	if r.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if end, err := r.Start.AddDays(pageLimit - 1); err == nil && end < r.End {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: model.MarketCN, Granularity: "day", Dates: &r}, nil
}

func (p *provider) registerTradeCalendar(c *guanchao.Client) error {
	scopes := []guanchao.Scope{{Market: model.MarketCN, Granularity: "day"}}
	return guanchao.RegisterFor(c, TradeCalendarEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, p.tradeCalendar), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (p *provider) tradeCalendar(ctx context.Context, dates model.DateRange, cursor string) (guanchao.Page[TradeDate], error) {
	var page guanchao.Page[TradeDate]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	days := []model.Date{dates.Start}
	for d := dates.Start; d < dates.End; {
		d, _ = d.AddDays(1) // 仅在合法闭区间内递增。
		days = append(days, d)
	}
	params := url.Values{"start": {string(dates.Start)}, "end": {string(dates.End)}, "limit": {strconv.Itoa(len(days))}}
	raw, err := p.read(ctx, tradeCalendarPath, params)
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN, Dates: &dates}}
	if errors.Is(err, model.ErrNotCovered) && !errors.Is(err, model.ErrRateLimited) {
		page.Result = model.Result[TradeDate]{Meta: meta, Completeness: model.NotCovered}
		return page, nil
	}
	if err != nil {
		return page, err
	}
	if !label.MatchString(raw.Source) {
		return page, model.ErrProtocol
	}
	meta.Collected = &raw.Received
	facts := TradeDate{Zone: "Asia/Shanghai", Upstream: raw.Source, ServiceStale: raw.Stale, Degraded: raw.Degraded, Reason: safeReason(raw.Reason)}
	if facts.ServiceAge, err = seconds(raw.Age); err != nil {
		return page, err
	}
	facts.RetryAfter, _ = seconds(raw.Retry) // 共享客户端已核对并安排退避。
	page.Result = tradeCalendarRows(raw.Data, days, meta, facts)
	return page, nil
}

func tradeCalendarRows(rows []json.RawMessage, days []model.Date, meta model.Provenance, facts TradeDate) model.Result[TradeDate] {
	out := model.Result[TradeDate]{Meta: meta, Completeness: model.Complete}
	fail := func(object string, cov model.Coverage, kind model.ErrorKind, err error) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Coverage: cov, Err: model.NewError(kind, err)})
	}
	if facts.Reason == "rate_limited" || facts.Reason == "upstream_rate_limited" {
		fail("calendar.availability", meta.Coverage, model.ErrRateLimited, nil)
	} else if facts.ServiceStale || facts.Degraded {
		fail("calendar.availability", meta.Coverage, model.ErrNotCovered, nil)
	}
	// 不按响应的位置配对。缺报、重复和字段错误分别定位，按请求顺序保留其余日期。
	reported := map[model.Date][]string{}
	for i, row := range rows {
		var entry struct {
			Date model.Date      `json:"日期"`
			Open json.RawMessage `json:"是否交易日"`
		}
		if json.Unmarshal(row, &entry) != nil || !meta.Coverage.Dates.Contains(entry.Date) {
			fail("calendar.row."+strconv.Itoa(i+1), meta.Coverage, model.ErrProtocol, nil)
			continue
		}
		var status string
		if json.Unmarshal(entry.Open, &status) != nil {
			status = "" // 仍须保留日期用于重复判断。
		}
		reported[entry.Date] = append(reported[entry.Date], status)
	}
	var gap bool
	for i := 0; i < len(days); i++ {
		d := days[i]
		window := &model.DateRange{Start: d, End: d}
		cov := model.Coverage{Market: model.MarketCN, Dates: window}
		values := reported[d]
		switch {
		case len(values) == 0:
			gap = true
			for i+1 < len(days) && len(reported[days[i+1]]) == 0 {
				i++
				window.End = days[i]
			}
			fail("calendar.gap", cov, model.ErrNotCovered, calendar.ErrGap)
		case len(values) > 1:
			fail("calendar.conflict", cov, model.ErrData, calendar.ErrConflict)
		case values[0] != "是" && values[0] != "否":
			fail("calendar.status", cov, model.ErrProtocol, nil)
		default:
			v := facts
			v.Date, v.Open = d, values[0] == "是"
			out.Records = append(out.Records, model.Record[TradeDate]{Value: v})
		}
	}
	// 短页只能确认缺日。用满请求额度仍有日期缺失时保留可能截断的信号。
	if gap && len(rows) >= len(days) {
		fail("calendar.limit", meta.Coverage, model.ErrNotCovered, guanchao.ErrTruncated)
	}
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return out
}
