package stock

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportedValue 是单票报价原值。来源有数值但未证实单位时保留空 Unit。
// 字段指针为空表示来源不提供该列，有列且缺数则保留 Missing。
type ReportedValue model.Value

// Convert 在已核实单位的前提下换算。按手上报时还须传入每手股数依据。
func (v ReportedValue) Convert(to model.Unit, spec *model.QuantitySpec) (model.Conversion, error) {
	if v.Unit == "" {
		return model.Conversion{}, model.ErrUnitMismatch
	}
	return model.Value(v).Convert(to, spec)
}

// ReportedQuote 保留单只证券当前取得的报告，未证明复权口径，不可直接充当未复权日线。
// Date 是来源业务日。At 只用来源行情时刻，Received 只用本次接收时刻。
// Session 是来源的原始阶段名。缺报、休市、零成交、停牌不可相互推定。
type ReportedQuote struct {
	ID              model.InstrumentID
	Symbol          string
	Echoed          bool // 为假时仅凭单票请求关联，来源没有回显代码。
	Version         string
	Upstream        string // 来源披露的上游标识，multi 不证明具体上游。
	Zone            string
	Date            model.Date
	At              *model.Instant
	Received        model.Instant
	Session         string
	Fields          QuoteFields[ReportedValue]
	Lot             *model.QuantitySpec
	Delivery        Delivery
	RefreshInterval time.Duration // 来源声明的刷新间隔，不是行情延迟。
	ServiceStale    bool
	ServiceAge      *time.Duration // 来源上次成功取数距今时长，不是行情年龄。
	Degraded        bool
	Reason          string // 仅保留公开的降级类别。
	RetryAfter      *time.Duration
}

// AgeAt 计算从行情时刻到观察时刻的时长，不判断当时是否已收到。来源只给日期时无法计算。
// 取 v.Received.Time() 可得本次收到报价时的年龄。
func (v ReportedQuote) AgeAt(observed time.Time) (time.Duration, error) {
	if v.At == nil {
		return 0, model.ErrTimeUncertain
	}
	if observed.IsZero() || v.At.String() == "" || observed.Before(v.At.Time()) {
		return 0, model.ErrInvalidTime
	}
	return observed.Sub(v.At.Time()), nil
}

// FreshnessAt 按上海交易日和调用方允许的最大年龄判断。已收到的前日或来源标旧报价为过期。
// 时间不明、缺少有效最新价或仅有降级报告时，不会声称在有效窗口内。
func (v ReportedQuote) FreshnessAt(observed time.Time, maxAge time.Duration) Freshness {
	return v.freshnessAt(observed, maxAge, "")
}

// poolDay 非空时还要对齐快照名单日。先核时刻，不能提前使用标旧信息。
func (v ReportedQuote) freshnessAt(observed time.Time, maxAge time.Duration, poolDay model.Date) Freshness {
	received := v.Received.Time()
	if received.IsZero() || observed.Before(received) || maxAge < 0 || v.Date.Validate() != nil {
		return FreshnessUnknown
	}
	if v.At != nil {
		at := v.At.Time()
		date, err := model.DateAt(at, "Asia/Shanghai")
		if err != nil || at.IsZero() || at.After(received) || date != v.Date {
			return FreshnessUnknown
		}
	}
	day, err := model.DateAt(observed, "Asia/Shanghai")
	if err != nil || day < v.Date || poolDay != "" && poolDay < v.Date {
		return FreshnessUnknown
	}
	if v.ServiceStale || day > v.Date || poolDay > v.Date {
		return Stale
	}
	age, err := v.AgeAt(observed)
	if err != nil {
		return FreshnessUnknown
	}
	if age > maxAge {
		return Stale
	}
	if v.Degraded || v.Fields.Last == nil || v.Fields.Last.Number == nil || v.Fields.Last.Number.Sign() <= 0 {
		return FreshnessUnknown
	}
	return InWindow
}

var reportedQuote = guanchao.NewEndpoint[model.InstrumentID, ReportedQuote]("stock.reported_quote", func(id model.InstrumentID) (guanchao.Scope, error) {
	if !validReportedID(id) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"}, nil
})

// ReportedQuoteEndpoint 按完整标识查询一只沪深北证券的当前原报，各来源覆盖范围独立。
// 无实际报价时刻、单位未核或缺列等情况需同时检查 Records、Failures 和返回错误。
func ReportedQuoteEndpoint() *guanchao.Endpoint[model.InstrumentID, ReportedQuote] {
	ep := *reportedQuote
	return &ep
}
