package ashareapi

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ETFMinute 是标准或以上账户的单只 ETF 分时，按返回条数计费。
const ETFMinute Product = "etf_minute"

// ETFMinuteQuery 的 Days 只能取 1 或 5，分别选当日或近五个交易日。
type ETFMinuteQuery struct {
	etf.QuoteRequest
	Days int
}

// ETFPoint 是人民币 ETF 的场内分时原报。Clock 为上海 HHMM，Date 以实际回显为准。
// Price 是二级市场每份价格。RawCumulativeVolume 是累计量原数。
// RawAmount 原样保留金额。来源明确 15:30 末点为当日累计，其他时点不推断累计或增量。
type ETFPoint struct {
	AccountDelivery
	ID                                    model.InstrumentID
	Symbol, Zone, Clock                   string
	Date                                  model.Date `json:",omitempty"`
	Currency                              model.Currency
	Price, RawCumulativeVolume, RawAmount *model.Decimal
}

// MinuteLabel 只返回分钟标签，不表示这一分钟发生了成交。日期缺失时拒绝构造时间。
func (v ETFPoint) MinuteLabel() (time.Time, error) {
	return minuteLabel(v.Date, v.Clock, minuteZone)
}

var etfMinutes = guanchao.NewEndpoint[ETFMinuteQuery, ETFPoint]("etf.reported_minute", func(q ETFMinuteQuery) (guanchao.Scope, error) {
	if q.Days != 1 && q.Days != 5 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "minute"}, q.QuoteRequest.Validate()
})

// ETFMinuteEndpoint 只取分时原报，不回退到匿名快照或净值。
func ETFMinuteEndpoint() *guanchao.Endpoint[ETFMinuteQuery, ETFPoint] { ep := *etfMinutes; return &ep }

func (a *account) registerETFMinute(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, ETFMinuteEndpoint(), Source, model.MethodOnline, etfScopes("minute"),
		builtin.Bind(Source, model.MethodOnline, a.etfMinute), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) etfMinute(ctx context.Context, q ETFMinuteQuery, cursor string) (guanchao.Page[ETFPoint], error) {
	req := minuteRequest{code: etfSymbol(q.ID), days: q.Days, id: &q.ID, amount: true, basis: "quantity_units", reason: model.ErrUnitMismatch}
	return readMinutes(ctx, a, req, cursor, func(r observedMinute) ETFPoint {
		return ETFPoint{AccountDelivery: r.delivery, ID: q.ID, Symbol: r.code, Zone: minuteZone, Date: r.day, Clock: r.clock, Currency: q.Currency, Price: r.price, RawCumulativeVolume: r.volume, RawAmount: r.amount}
	})
}
