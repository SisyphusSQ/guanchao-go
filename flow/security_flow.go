package flow

import (
	"context"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// OrderDefinition 保存来源对单档的判定依据。条件和方向无法确认时留空，只返回原记录。
type OrderDefinition struct {
	Band      string
	Criteria  string
	Direction string
	Method    string
	Currency  model.Currency
	Kind      EvidenceKind
}

// OrderFlow 只接收二级市场成交分档，不能填 ETF 申赎或份额变化。
// Turnover 为同标的同观察区间的全档成交额，只作占比分母，不能跨档重复累加。
type OrderFlow struct {
	ID         model.InstrumentID
	Point      FlowPoint
	Frequency  Frequency
	Evidence   FlowEvidence
	Definition OrderDefinition
	Amounts    Amounts
	Turnover   *model.Value
}

func (v OrderFlow) observation() (FlowPoint, FlowEvidence) { return v.Point, v.Evidence }

func (v OrderFlow) clone() OrderFlow {
	v.Evidence = v.Evidence.clone()
	v.Amounts = v.Amounts.clone()
	v.Turnover = copyValue(v.Turnover)
	return v
}

// SecurityFlowRequest 向来源查询单票单档的原始版本。Times 可选，按分钟起点或快照时刻左闭右开。
type SecurityFlowRequest struct {
	ID        model.InstrumentID
	Dates     model.DateRange
	Frequency Frequency
	Band      string
	Times     *model.TimeRange
}

func (q SecurityFlowRequest) scope() (guanchao.Scope, error) {
	if q.ID.Validate() != nil || !validVenue(q.ID.Venue) || q.ID.Asset != model.AssetStock && q.ID.Asset != model.AssetETF ||
		q.Dates.Validate() != nil || strings.TrimSpace(q.Band) == "" ||
		q.Frequency != Daily && q.Frequency != PerMinute && q.Frequency != Snapshot {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if t := q.Times; t != nil {
		if q.Frequency == Daily || t.Validate() != nil || !t.End.After(t.Start) ||
			q.Frequency == PerMinute && (!t.Start.Equal(t.Start.Truncate(time.Minute)) || !t.End.Equal(t.End.Truncate(time.Minute))) {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		start, _ := model.DateAt(t.Start, "Asia/Shanghai")
		end, _ := model.DateAt(t.End.Add(-time.Nanosecond), "Asia/Shanghai")
		if q.Dates.Start != start || q.Dates.End != end {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: string(q.Frequency), Dates: &q.Dates}, nil
}

func (q SecurityFlowRequest) matches(v OrderFlow) bool {
	return q.ID == v.ID && q.Band == v.Definition.Band && q.Frequency == v.Frequency && q.Dates.Contains(v.Point.Date) &&
		v.Point.valid(q.Frequency, "Asia/Shanghai") && (q.Times == nil || q.Times.Contains(v.Point.At))
}

var securityFlow = guanchao.NewEndpoint[SecurityFlowRequest, OrderFlow]("flow.security", SecurityFlowRequest.scope)

// SecurityFlowEndpoint 返回未经时点筛选的原生分档端点。
func SecurityFlowEndpoint() *guanchao.Endpoint[SecurityFlowRequest, OrderFlow] {
	ep := *securityFlow
	return &ep
}

// SecurityFlowSource 分页提供授权的原始成交分档。
type SecurityFlowSource = observationSource[SecurityFlowRequest, OrderFlow]

// NewSecurityFlowSource 复制调用方有权处理的个股和 ETF 资料。
func NewSecurityFlowSource(name string, size int, rows ...OrderFlow) (*SecurityFlowSource, error) {
	s, err := newObservations(name, size, rows, SecurityFlowEndpoint(), func(v OrderFlow) SecurityFlowRequest {
		return SecurityFlowRequest{ID: v.ID, Dates: dayRange(v.Point.Date), Frequency: v.Frequency, Band: v.Definition.Band}
	})
	if err != nil {
		return nil, err
	}
	// 板块逐日回放会反复查询单只证券。只索引行号，保留含修订记录的原始顺序与分页边界。
	byID := make(map[model.InstrumentID][]int)
	for i, row := range s.rows {
		byID[row.ID] = append(byID[row.ID], i)
	}
	s.positions = func(q SecurityFlowRequest) []int {
		if positions := byID[q.ID]; positions != nil {
			return positions
		}
		return []int{}
	}
	return s, nil
}

// SecurityFlowQuery 以统一时点重放来源。缺日历时只展示已知观察值。
type SecurityFlowQuery struct {
	SecurityFlowRequest
	AsOf     time.Time
	Calendar *calendar.Calendar
}

// SecurityFlow 的 Money 同时保留来源净额和两侧相减的结果。二者矛盾时 Net 留空。
type SecurityFlow struct {
	Raw      OrderFlow
	Money    Money
	Net      *model.Decimal
	Turnover *model.Conversion
}

// FlowWindow 保留同口径完整窗口的本地合计，单位为主币。缺少任一观察点的成交额时 Turnover 留空。
type FlowWindow struct {
	Meta       model.Provenance
	Publisher  string
	Definition OrderDefinition
	Net        model.Decimal
	Turnover   *model.Decimal
}

// SecurityFlowReport 的 Window 只在已核对完整、同定义且可加时给出。
type SecurityFlowReport struct {
	Observations[SecurityFlow]
	Request SecurityFlowRequest
	AsOf    time.Time
	Window  *FlowWindow
}

// TradingWindow 按已发布的市场日历向前取 n 个开市日，包含截止日当天有交易的情况。
// 遇到未知日历即报错，不按已有数据条数补足。
func TradingWindow(cal *calendar.Calendar, end model.Date, n int, asOf time.Time) (model.DateRange, error) {
	if cal == nil || n < 1 || end.Validate() != nil || asOf.IsZero() {
		return model.DateRange{}, model.ErrInvalidRequest
	}
	var dates model.DateRange
	for i := range n {
		d, err := cal.Previous(end, i == 0, asOf)
		if err != nil {
			return model.DateRange{}, err
		}
		if i == 0 {
			dates.End = d.Date
		}
		dates.Start, end = d.Date, d.Date
	}
	return dates, nil
}

func normalizeFlow(v OrderFlow) (SecurityFlow, error) {
	if err := v.Evidence.check(v.Point, v.Frequency, "Asia/Shanghai"); err != nil {
		return SecurityFlow{}, err
	}
	def := v.Definition
	if def.Currency.Validate() != nil || def.Kind != Observation && def.Kind != Estimate {
		return SecurityFlow{}, model.ErrInvalidValue
	}
	m, err := money(v.Amounts, def.Currency)
	if err != nil {
		return SecurityFlow{}, err
	}
	t, err := convert(v.Turnover, def.Currency, false)
	if err != nil {
		return SecurityFlow{}, err
	}
	net := number(m.ReportedNet)
	if net == nil {
		net = m.Net
	} else if m.Net != nil && m.Net.Cmp(*net) != 0 {
		net = nil
	}
	return SecurityFlow{Raw: v, Money: m, Net: net, Turnover: t}, nil
}

// QuerySecurityFlows 核对分档定义、原始频率、实际公开时间与交易日窗口。不将盘中累计值相加。
func QuerySecurityFlows(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q SecurityFlowQuery) (SecurityFlowReport, error) {
	if c == nil || q.AsOf.IsZero() {
		return SecurityFlowReport{}, model.ErrInvalidRequest
	}
	if cal := q.Calendar; cal != nil && (cal.Info().Venue != q.ID.Venue || cal.Info().Zone != "Asia/Shanghai") {
		return SecurityFlowReport{}, model.ErrInvalidRequest
	}
	q.Times = copyOf(q.Times)
	out := SecurityFlowReport{Request: q.SecurityFlowRequest, AsOf: q.AsOf}
	err := readObservations(ctx, c, sel, SecurityFlowEndpoint(), "flow.security", q.SecurityFlowRequest, q.AsOf, &out.Observations, normalizeFlow)
	if err != nil {
		return out, err
	}
	if err := out.audit(ctx, q); err != nil {
		return SecurityFlowReport{}, err
	}
	if err := out.finish(); err != nil {
		return out, err
	}
	err = out.sum()
	return out, err
}
