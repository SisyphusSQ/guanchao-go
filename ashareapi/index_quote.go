package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/index"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/model"
)

const (
	// IndexRollingDays 查询日期级指数日线，使用匿名脚本配额，不能用于确认实时性。
	IndexRollingDays Product = "cn_index_rolling_days"
	// IndexMinute 为本人持有的标准及以上账户指数分时权限，按条数计费。
	IndexMinute Product = "cn_index_minute"
)

func indexScopes(grain string) []guanchao.Scope {
	return []guanchao.Scope{
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetIndex, Granularity: grain},
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetIndex, Granularity: grain},
	}
}

func (a *account) registerIndexMinute(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, index.IntradayEndpoint(), Source, model.MethodOnline, indexScopes("minute"), builtin.Bind(Source, model.MethodOnline, a.indexMinute), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) indexMinute(ctx context.Context, q index.IntradayRequest, cursor string) (guanchao.Page[index.IntradayPoint], error) {
	req := minuteRequest{code: stockCode(q.ID), days: q.Days, id: &q.ID, amount: true, basis: "turnover", reason: index.ErrUnverifiedTurnover}
	return readMinutes(ctx, a, req, cursor, func(r observedMinute) index.IntradayPoint {
		d := r.delivery
		obs := index.Observation{QuoteRequest: q.QuoteRequest, Symbol: r.code, Zone: minuteZone, Version: "ashareapi-v1.minute", Upstream: d.Upstream, Echoed: true,
			Date: r.day, Received: d.Received, ServiceStale: d.ServiceStale, Degraded: d.Degraded, ServiceAge: d.ServiceAge, RetryAfter: d.RetryAfter, Reason: d.Reason}
		if r.day != "" {
			// minuteRows 已核对上海日期、标签及收包时刻。
			at, _ := minuteLabel(r.day, r.clock, minuteZone)
			label, _ := model.ParseInstant(at.Format(time.RFC3339))
			obs.At = &label
		}
		return index.IntradayPoint{Observation: obs, Clock: r.clock, Price: r.price, CumulativeVolume: r.volume, RawAmount: r.amount}
	})
}

func (p *provider) registerIndexRolling(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, index.RollingDaysEndpoint(), Source, model.MethodOnline, indexScopes("day"), builtin.Bind(Source, model.MethodOnline, p.indexRolling), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (p *provider) indexRolling(ctx context.Context, q index.QuoteRequest, cursor string) (guanchao.Page[index.ReportedQuote], error) {
	var page guanchao.Page[index.ReportedQuote]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	symbol := stockCode(q.ID)
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market}}
	raw, err := p.read(ctx, "kline", url.Values{"code": {symbol}, "period": {"day"}, "count": {"2"}})
	if errors.Is(err, model.ErrNotCovered) && !errors.Is(err, model.ErrRateLimited) {
		out.Completeness = model.NotCovered
		return page, nil
	}
	if err != nil {
		return page, err
	}
	if !label.MatchString(raw.Source) || len(raw.Data) > 2 {
		return page, raw.rejected(model.ErrProtocol)
	}
	obs := index.Observation{QuoteRequest: q, Symbol: symbol, Zone: minuteZone, Version: "ashareapi-v1.kline.day", Upstream: raw.Source, Received: raw.Received,
		ServiceStale: raw.Stale, Degraded: raw.Degraded, Reason: safeReason(raw.Reason)}
	obs.ServiceAge, err = seconds(raw.Age)
	if err != nil {
		return page, raw.rejected(err)
	}
	obs.RetryAfter, _ = seconds(raw.Retry)
	out.Meta.Collected = &raw.Received
	today, err := model.DateAt(raw.Received.Time(), minuteZone)
	if err != nil {
		return page, raw.rejected(err)
	}
	gap := func(field string, kind model.ErrorKind, err error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: field, Coverage: out.Meta.Coverage, Err: model.NewError(kind, err)})
	}
	if len(raw.priceFailures(symbol, out.Meta.Coverage)) != 0 || obs.RetryAfter != nil && *obs.RetryAfter > 0 {
		gap("availability", model.ErrRateLimited, nil)
	}
	if obs.ServiceStale || obs.Degraded {
		gap("cache", model.ErrNotCovered, nil)
	}
	gap("quote_time", model.ErrNotCovered, model.ErrTimeUncertain)
	gap("turnover", model.ErrNotCovered, index.ErrUnverifiedTurnover)
	if len(raw.Data) < 2 {
		gap("window", model.ErrNotCovered, nil)
	}
	switch string(raw.RangeCapped) {
	case "", "false", "null":
	default:
		page.Info.Truncated = true
		gap("range", model.ErrNotCovered, guanchao.ErrTruncated)
	}
	// 保留原序，不按日期重排来掩盖来源异常，坏行不提升另一行的时效。
	var previous model.Date
	for i, row := range raw.Data {
		var r struct {
			priceDay
			Amount, Turnover json.RawMessage
		}
		pos := "row." + strconv.Itoa(i+1)
		if json.Unmarshal(row, &r) != nil || r.Date == "" || r.Code != "" && r.Code != symbol || r.Symbol != "" && r.Symbol != symbol {
			gap(pos, model.ErrProtocol, nil)
			continue
		}
		if r.Date > today || previous != "" && r.Date >= previous {
			gap(pos, model.ErrData, model.ErrInvalidTime)
			if r.Date == previous {
				out.Records = nil
			}
			continue
		}
		previous = r.Date
		v := index.ReportedQuote{Observation: obs, RefreshInterval: 5 * time.Minute, AmountUnit: model.UnitCurrency}
		v.RollingRank = i + 1
		v.Echoed = r.echoed()
		v.Date = r.Date
		// 当日指数按股，历史按手。缓存或较旧的首日可能跨日，没有生成日证据时保留原数。
		if r.Date == today {
			v.VolumeUnit = model.UnitShare
		} else if i > 0 && len(out.Records) == 1 {
			v.VolumeUnit = model.UnitLot
		}
		for _, f := range []struct {
			key  string
			data json.RawMessage
			dst  **model.Decimal
		}{
			{"last", r.Last, &v.Last}, {"open", r.Open, &v.Open}, {"high", r.High, &v.High}, {"low", r.Low, &v.Low},
			{"amount", r.Amount, &v.RawAmount}, {"volume", r.Volume, &v.RawVolume}, {"turnover", r.Turnover, &v.TurnoverPercent},
		} {
			n, e := rawNumber(f.data)
			if e != nil {
				gap(pos+"."+f.key, e.Kind, e)
				continue
			}
			if n.Sign() < 0 {
				gap(pos+"."+f.key, model.ErrData, model.ErrInvalidValue)
				continue
			}
			*f.dst = n
		}
		if v.Last == nil && v.Open == nil && v.High == nil && v.Low == nil && v.RawVolume == nil && v.RawAmount == nil && v.TurnoverPercent == nil {
			continue
		}
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: r.Date, End: r.Date}
		out.Records = append(out.Records, model.Record[index.ReportedQuote]{Value: v, Meta: &meta})
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}
