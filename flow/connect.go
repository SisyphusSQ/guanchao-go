package flow

import (
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Channel 区分两条北向及两条南向路径。南向证券按 HK:XHKG 标识。
type Channel string

const (
	ShanghaiNorth Channel = "sh_north"
	ShenzhenNorth Channel = "sz_north"
	ShanghaiSouth Channel = "sh_south"
	ShenzhenSouth Channel = "sz_south"
)

func (c Channel) north() bool { return c == ShanghaiNorth || c == ShenzhenNorth }

func (c Channel) target() (model.Market, model.Venue, string) {
	switch c {
	case ShanghaiNorth:
		return model.MarketCN, model.VenueXSHG, "Asia/Shanghai"
	case ShenzhenNorth:
		return model.MarketCN, model.VenueXSHE, "Asia/Shanghai"
	case ShanghaiSouth, ShenzhenSouth:
		return "HK", "XHKG", "Asia/Hong_Kong"
	}
	return "", "", ""
}

func (c Channel) start() model.Date {
	if c == ShanghaiNorth || c == ShanghaiSouth {
		return "2014-11-17"
	}
	return "2016-12-05"
}

const (
	northIntradayChange        model.Date = "2024-05-13"
	connectDisclosureChange    model.Date = "2024-08-19"
	northPublicationTradingDay            = 5
)

// ConnectDisclosure 描述指定日的正式披露机制边界，不能证明当天开市、证券入选、
// 数据存在或实际发布时间。HoldingTradingDay 仅北向季报填下一季第几个通道交易日。
type ConnectDisclosure struct {
	Channel                        Channel
	Day                            model.Date
	Market                         model.Market
	Venue                          model.Venue
	Zone                           string
	IntradayTurnover, DailyBuySell bool
	HoldingFrequency               Frequency
	HoldingTradingDay              int
}

// Disclosure 给出正式交易总额盘中快照、日买卖金额及个券持有量的披露范围。
// 不将当前制度套用到历史，也不把供应商的交易日标签当成统计期或披露时间。
func (c Channel) Disclosure(day model.Date) (ConnectDisclosure, error) {
	market, venue, zone := c.target()
	if market == "" || day.Validate() != nil {
		return ConnectDisclosure{}, model.ErrInvalidRequest
	}
	if day < c.start() {
		return ConnectDisclosure{}, ErrConnectField
	}
	rule := ConnectDisclosure{Channel: c, Day: day, Market: market, Venue: venue, Zone: zone, HoldingFrequency: Daily}
	intraday := ConnectSeries{Channel: c, Kind: Official, Field: ConnectTurnover, Frequency: Snapshot}
	daily := ConnectSeries{Channel: c, Kind: Official, Field: ConnectBuy, Frequency: Daily}
	rule.IntradayTurnover = intraday.publishedField(day)
	rule.DailyBuySell = daily.publishedField(day)
	if c.north() && day >= connectDisclosureChange {
		rule.HoldingFrequency = Quarterly
		rule.HoldingTradingDay = northPublicationTradingDay
	}
	return rule, nil
}

// ConnectField 逐项查询，成交额、额度、持有数量和推断相互独立。
type ConnectField string

const (
	ConnectTurnover      ConnectField = "turnover"
	ConnectETFTurnover   ConnectField = "etf_turnover"
	ConnectBuy           ConnectField = "buy"
	ConnectSell          ConnectField = "sell"
	ConnectNet           ConnectField = "net"
	ConnectTrades        ConnectField = "trades"
	ConnectBuyTrades     ConnectField = "buy_trades"
	ConnectSellTrades    ConnectField = "sell_trades"
	ConnectHolding       ConnectField = "holding"
	ConnectHoldingChange ConnectField = "holding_change"
	ConnectQuota         ConnectField = "quota"
)

// ConnectSeries 是一条互联互通序列。ID 留空代表通道整体，个券须提供完整身份。
// 独立观测和估算必须按各自方法编号查询。Kind 不允许留空或自动降级。
type ConnectSeries struct {
	Channel   Channel
	Field     ConnectField
	Kind      EvidenceKind
	Method    string
	Frequency Frequency
	ID        *model.InstrumentID `json:",omitempty"`
}

func (s ConnectSeries) single() bool { return s.ID != nil }

func (s ConnectSeries) asset() model.AssetClass {
	if s.ID == nil {
		return ""
	}
	return s.ID.Asset
}

func (s ConnectSeries) same(t ConnectSeries) bool {
	if s.single() != t.single() || s.single() && *s.ID != *t.ID {
		return false
	}
	s.ID, t.ID = nil, nil
	return s == t
}

func (s ConnectSeries) valid() bool {
	market, venue, _ := s.Channel.target()
	if market == "" || s.single() && (s.ID.Validate() != nil || s.ID.Market != market || s.ID.Venue != venue ||
		s.ID.Asset != model.AssetStock && s.ID.Asset != model.AssetETF) {
		return false
	}
	if s.Kind != Official && s.Kind != Estimate && s.Kind != Observation ||
		s.Kind != Official && !label.MatchString(s.Method) {
		return false
	}
	switch s.Frequency {
	case Daily, PerMinute, Snapshot, Monthly, Quarterly, Yearly:
	default:
		return false
	}
	switch s.Field {
	case ConnectTurnover, ConnectBuy, ConnectSell, ConnectNet:
		return true
	case ConnectETFTurnover, ConnectQuota, ConnectTrades, ConnectBuyTrades, ConnectSellTrades:
		return !s.single()
	case ConnectHolding, ConnectHoldingChange:
		return s.single()
	default:
		return false
	}
}

// ConnectRequest 以观察截止日为范围，不能混合通道、频率及证据类型。
type ConnectRequest struct {
	ConnectSeries
	Dates model.DateRange
}

func (q ConnectRequest) scope() (guanchao.Scope, error) {
	if !q.valid() || q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	market, venue, _ := q.Channel.target()
	return guanchao.Scope{Market: market, Venue: venue, Asset: q.asset(), Granularity: string(q.Frequency), Dates: &q.Dates}, nil
}

func (q ConnectRequest) matches(v ConnectInput) bool {
	_, _, zone := q.Channel.target()
	return q.same(v.ConnectSeries) && q.Dates.Contains(v.Point.Date) && v.Point.valid(q.Frequency, zone)
}

// ConnectInput 是一条明确来源、日期、字段与频率的原始记录。
// Count 只用于成交笔数，QuotaSufficient 表示只披露额度充足。其余指标填 Value。
// 持仓变化须列出比较基准日。Rank 只指成交活跃榜原排名。
type ConnectInput struct {
	ConnectSeries
	Point           FlowPoint
	Evidence        FlowEvidence
	Value           *model.Value
	Count           *int64
	QuotaSufficient bool
	Previous        model.Date `json:",omitempty"`
	Rank            int
}

func (v ConnectInput) observation() (FlowPoint, FlowEvidence) { return v.Point, v.Evidence }
func (v ConnectInput) clone() ConnectInput {
	v.ID = copyOf(v.ID)
	v.Evidence = v.Evidence.clone()
	v.Count = copyOf(v.Count)
	v.Value = copyValue(v.Value)
	return v
}

var connect = guanchao.NewEndpoint[ConnectRequest, ConnectInput]("flow.connect", ConnectRequest.scope)

// ConnectEndpoint 返回尚未按信息时点筛选的原始端点。
func ConnectEndpoint() *guanchao.Endpoint[ConnectRequest, ConnectInput] { ep := *connect; return &ep }

// ConnectSource 分通道提供调用方获权的历史资料。
type ConnectSource = observationSource[ConnectRequest, ConnectInput]

// NewConnectSource 创建只读来源。禁止把公开披露改标为独立获权观测。
func NewConnectSource(name string, size int, rows ...ConnectInput) (*ConnectSource, error) {
	return newObservations(name, size, rows, ConnectEndpoint(), func(v ConnectInput) ConnectRequest {
		return ConnectRequest{ConnectSeries: v.ConnectSeries, Dates: dayRange(v.Point.Date)}
	})
}

// publishedField 仅表达已核对的机制边界，不证明某日开市、某股入选或某一字段确实发布。
func (s ConnectSeries) publishedField(date model.Date) bool {
	if date < s.Channel.start() || (s.asset() == model.AssetETF || s.Field == ConnectETFTurnover) && date < "2022-07-04" {
		return false
	}
	if s.Kind != Official {
		return true
	}
	intraday := s.Frequency == Snapshot || s.Frequency == PerMinute
	switch s.Field {
	case ConnectQuota:
		return s.Frequency == Snapshot
	case ConnectHoldingChange:
		return false
	case ConnectHolding:
		if s.Channel.north() && date >= connectDisclosureChange {
			return s.Frequency == Quarterly
		}
		return s.Frequency == Daily
	}
	if intraday {
		return s.Channel.north() && date < northIntradayChange && s.Frequency == Snapshot && !s.single() &&
			(s.Field == ConnectBuy || s.Field == ConnectSell || s.Field == ConnectTurnover)
	}
	if s.Frequency != Daily && s.Frequency != Monthly && s.Frequency != Yearly {
		return false
	}
	if date >= connectDisclosureChange {
		if s.Channel.north() {
			return s.Field == ConnectTurnover || s.Field == ConnectTrades || s.Field == ConnectETFTurnover
		}
		return s.Field != ConnectNet
	}
	return true
}

// ConnectRow 按字段保留原记录，金额归一到原币主单位，数量归一到股或基金份额。
type ConnectRow struct {
	Raw       ConnectInput
	Converted *model.Conversion
}

func normalizeConnect(v ConnectInput) (ConnectRow, error) {
	if !v.publishedField(v.Point.Date) {
		return ConnectRow{}, ErrConnectField
	}
	_, _, zone := v.Channel.target()
	if err := v.Evidence.check(v.Point, v.Frequency, zone); err != nil {
		return ConnectRow{}, err
	}
	ranked := v.single() && v.Field != ConnectHolding && v.Field != ConnectHoldingChange
	if v.Rank < 0 || !ranked && v.Rank != 0 || ranked && v.Kind == Official && (v.Rank < 1 || v.Rank > 10) {
		return ConnectRow{}, model.ErrInvalidValue
	}
	if v.Field == ConnectHoldingChange {
		if v.Previous.Validate() != nil || v.Previous >= v.Point.Date || !v.publishedField(v.Previous) {
			return ConnectRow{}, model.ErrInvalidTime
		}
	} else if v.Previous != "" {
		return ConnectRow{}, model.ErrInvalidTime
	}
	row := ConnectRow{Raw: v}
	if v.QuotaSufficient {
		if v.Field != ConnectQuota || v.Value != nil || v.Count != nil {
			return ConnectRow{}, model.ErrInvalidValue
		}
		return row, nil
	}
	if v.Field == ConnectTrades || v.Field == ConnectBuyTrades || v.Field == ConnectSellTrades {
		if v.Count == nil || *v.Count < 0 || v.Value != nil {
			return ConnectRow{}, model.ErrInvalidValue
		}
		return row, nil
	}
	if v.Value == nil || v.Count != nil {
		return ConnectRow{}, model.ErrInvalidValue
	}
	unit := model.UnitCurrency
	quantity := v.Field == ConnectHolding || v.Field == ConnectHoldingChange
	if quantity {
		unit = model.UnitShare
		if v.ID.Asset == model.AssetETF {
			unit = model.UnitFundShare
		}
	}
	c, err := v.Value.Convert(unit, nil)
	if err != nil {
		return ConnectRow{}, err
	}
	if n := c.Normalized.Number; n != nil {
		if quantity && !n.Rat().IsInt() || n.Sign() < 0 && v.Field != ConnectNet && v.Field != ConnectHoldingChange && v.Field != ConnectQuota {
			return ConnectRow{}, model.ErrInvalidValue
		}
	}
	row.Converted = &c
	return row, nil
}
