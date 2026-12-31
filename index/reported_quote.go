package index

import (
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// QuoteRequest 使用已核对的场所指数标识和发布方。Publisher 由调用方提供，
// 不把行情代码解释为编制方法版本，也不能仅用同码股票替代指数。
type QuoteRequest struct {
	ID        model.InstrumentID
	Publisher string
}

// Validate 检查当前已核对的沪深指数报价代码形态。别名有效期仍由使用者核实。
func (q QuoteRequest) Validate() error {
	if _, err := detailScope(q.ID); err != nil || !given(q.Publisher) {
		return model.ErrInvalidRequest
	}
	id := q.ID
	if id.Venue == model.VenueXSHG && strings.HasPrefix(id.Code, "000") ||
		id.Venue == model.VenueXSHE && strings.HasPrefix(id.Code, "399") {
		return nil
	}
	return model.ErrUnsupported
}

func (q QuoteRequest) scope(grain string) (guanchao.Scope, error) {
	if err := q.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: grain}, nil
}

// Observation 分开记录行情标签和实际收包。At 为空时不能用收包、缓存或刷新
// 周期推定行情时刻。分钟产品的 At 为有日期的分钟标签，未必是最后一次更新。
type Observation struct {
	QuoteRequest
	Symbol, Zone, Version, Upstream string
	Echoed                          bool
	Date                            model.Date
	At                              *model.Instant `json:",omitempty"`
	Received                        model.Instant
	ServiceStale, Degraded          bool
	ServiceAge, RetryAfter          *time.Duration `json:",omitempty"`
	Reason                          string         `json:",omitempty"`
}

// AgeAt 返回观测时刻与原报时间标签之差。若缓存已旧或服务降级，返回可计算
// 的差值及未覆盖错误。未取得该行前，不可声称当时已能看到这个标签。
func (o Observation) AgeAt(asOf time.Time) (time.Duration, error) {
	if o.At == nil || o.At.Time().IsZero() || o.Date == "" || o.Received.Time().IsZero() {
		return 0, model.ErrTimeUncertain
	}
	day, err := model.DateAt(o.At.Time(), o.Zone)
	if err != nil || day != o.Date || o.At.Time().After(o.Received.Time()) || asOf.Before(o.Received.Time()) {
		return 0, model.ErrInvalidTime
	}
	age := asOf.Sub(o.At.Time())
	if o.ServiceStale || o.Degraded {
		return age, model.ErrNotCovered
	}
	return age, nil
}

// ReportedQuote 保留一次报价或一根滚动日线。Last、PreviousClose、Open、High、Low
// 均为指数点。成交统计范围未确认，RawVolume 与 RawAmount 只按各自原报单位读取。
// TurnoverPercent 为来源百分数，不能当作成份股等权换手率。RollingRank 仅用于
// 两根滚动日线，1 为来源首行，2 为次行，首行异常时保留次行原序号。
type ReportedQuote struct {
	Observation
	RollingRank                           int
	Session                               string
	Last, PreviousClose, Open, High, Low  *model.Decimal
	RawVolume, RawAmount, TurnoverPercent *model.Decimal
	VolumeUnit, AmountUnit                model.Unit
	RefreshInterval                       time.Duration
}

// Change 只用同一条原报中的最新点位与正昨收计算点数差及涨跌比值。
// 比值 0.01 表示上涨 1%。不会拿相邻日线代替来源昨收。
func (v ReportedQuote) Change(scale int, mode model.Rounding) (points, ratio model.Decimal, err error) {
	if v.Last == nil || v.PreviousClose == nil || v.Last.Sign() <= 0 || v.PreviousClose.Sign() <= 0 {
		return points, ratio, model.ErrNotCovered
	}
	points, err = v.Last.Sub(*v.PreviousClose)
	if err == nil {
		ratio, err = points.Quo(*v.PreviousClose, scale, mode)
	}
	return
}

// IntradayRequest 查询单个指数当日或最近五个交易日分时，Days 只允许 1 或 5。
type IntradayRequest struct {
	QuoteRequest
	Days int
}

// IntradayPoint 为分时原报。Clock 为上海 HHMM，Date 缺失时不能确定交易日。
// Price 按指数点计。成交量为累计原数，成交额累计口径和统计范围未获确认。
type IntradayPoint struct {
	Observation
	Clock                              string
	Price, CumulativeVolume, RawAmount *model.Decimal
}

var quoteEP = guanchao.NewEndpoint[QuoteRequest, ReportedQuote]("index.reported_quote", func(q QuoteRequest) (guanchao.Scope, error) { return q.scope("snapshot") })
var rollingEP = guanchao.NewEndpoint[QuoteRequest, ReportedQuote]("index.rolling_days", func(q QuoteRequest) (guanchao.Scope, error) { return q.scope("day") })
var intradayEP = guanchao.NewEndpoint[IntradayRequest, IntradayPoint]("index.reported_intraday", func(q IntradayRequest) (guanchao.Scope, error) {
	if q.Days != 1 && q.Days != 5 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return q.scope("minute")
})

// ReportedQuoteEndpoint 读取带来源时间的单指数报价。是否达到实时要求需另核。
func ReportedQuoteEndpoint() *guanchao.Endpoint[QuoteRequest, ReportedQuote] {
	ep := *quoteEP
	return &ep
}

// RollingDaysEndpoint 读取最近两根日期级滚动日线。首行可能停更，不能视作实时报价。
func RollingDaysEndpoint() *guanchao.Endpoint[QuoteRequest, ReportedQuote] {
	ep := *rollingEP
	return &ep
}

// IntradayEndpoint 读取单指数分时，不补空分钟或自动切换为分钟 K 线。
func IntradayEndpoint() *guanchao.Endpoint[IntradayRequest, IntradayPoint] {
	ep := *intradayEP
	return &ep
}

// Freshness 表示当前报价对指定观察窗口的适用程度，不代表发布方定稿。
type Freshness string

const (
	// FreshnessUnknown 表示时间、价格或交付状况无法核实。
	FreshnessUnknown Freshness = "unknown"
	// Stale 表示来源已标旧、跨日或超过指定窗口。
	Stale Freshness = "stale"
	// InWindow 表示行情时刻落在窗口内，不能据此确认没有上游延迟。
	InWindow Freshness = "in_window"
)

// FreshnessAt 按上海业务日及来源行情时刻检查时效。日期级当日快照仍为未知。
func (v ReportedQuote) FreshnessAt(asOf time.Time, maxAge time.Duration) Freshness {
	day, err := model.DateAt(asOf, v.Zone)
	if err != nil || maxAge < 0 || v.Date.Validate() != nil || v.Received.Time().IsZero() || asOf.Before(v.Received.Time()) || v.Date > day {
		return FreshnessUnknown
	}
	if v.ServiceStale || day > v.Date {
		return Stale
	}
	age, err := v.AgeAt(asOf)
	if err != nil || v.Last == nil || v.Last.Sign() <= 0 {
		return FreshnessUnknown
	}
	if age > maxAge {
		return Stale
	}
	return InWindow
}
