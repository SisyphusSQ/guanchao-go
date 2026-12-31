package stock

import (
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// IntradayRequest 指定独立核实的人民币股票和服务端日数档位。
// Days=1 查询当日或最新交易日，只有明确支持五日档的产品可填 5。不能指定历史日期。
type IntradayRequest struct {
	ID       model.InstrumentID
	Currency model.Currency
	Days     int
}

// PriceMeaning 区分分时点价和一分钟 K 线的收盘列。二者都不能代替逐笔成交或均价。
type PriceMeaning string

const (
	PointPrice  PriceMeaning = "point"
	MinuteClose PriceMeaning = "minute_close"
)

// FlowBasis 描述单列量额对应的时间范围。零值表示未核明，禁止当作增量相加。
type FlowBasis string

const (
	CumulativeFlow FlowBasis = "cumulative"
	IntervalFlow   FlowBasis = "interval"
)

// IntradayPoint 是单个分时标签对应的来源快照。日期缺失时只留 Clock（上海 HHMM），
// 不拿接收日期补值。At 是来源标签，不能自动当作成交时间或窗口结束时间。
// 金额和数量保留原数，未知单位为空。未提供均价时 Average 为 nil。
type IntradayPoint struct {
	ID                              model.InstrumentID
	Symbol, Version, Upstream       string
	Echoed                          bool
	Zone, Clock                     string
	Date                            model.Date     `json:",omitempty"`
	At                              *model.Instant `json:",omitempty"`
	Received                        model.Instant
	Currency                        model.Currency
	Meaning                         PriceMeaning
	Open, High, Low, Price, Average *model.Decimal
	Volume, Amount                  *model.Decimal
	VolumeUnit, AmountUnit          model.Unit
	VolumeBasis, AmountBasis        FlowBasis
	Delivery                        Delivery
	ServiceStale, Degraded          bool
	ServiceAge, RetryAfter          *time.Duration
	Reason                          string
}

var intradayEndpoint = guanchao.NewEndpoint[IntradayRequest, IntradayPoint]("stock.reported_intraday", func(q IntradayRequest) (guanchao.Scope, error) {
	if !validReportedID(q.ID) || len(q.ID.Code) != 6 || strings.Trim(q.ID.Code, "0123456789") != "" || q.Currency.Validate() != nil || q.Days != 1 && q.Days != 5 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if q.Currency != model.CurrencyCNY {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "minute"}, nil
})

// IntradayEndpoint 获取指定产品的分时原报。保留未证的交易日、量额单位与覆盖缺口。
// 获得时段和标签定义后，使用 AlignIntraday 提取本次接收日的实际时段。
func IntradayEndpoint() *guanchao.Endpoint[IntradayRequest, IntradayPoint] {
	ep := *intradayEndpoint
	return &ep
}
