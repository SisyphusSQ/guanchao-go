package security

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// TradingStatus 表示所查交易日或场内时刻有证据支持的状态，不承诺成交。
type TradingStatus string

const (
	TradingUnknown  TradingStatus = "unknown"          // 证据不足或冲突。
	MarketClosed    TradingStatus = "market_closed"    // 场所全天休市。
	OutsideSession  TradingStatus = "outside_session"  // 查询时刻在该交易日场次之外。
	ListingInactive TradingStatus = "listing_inactive" // 上市阶段不允许交易。
	Halted          TradingStatus = "halted"           // 确认整日或所查时刻停牌。
	IntradayHalt    TradingStatus = "intraday_halt"    // 日内有停牌区间，不代表全天停牌。
	Resumed         TradingStatus = "resumed"          // 当日或指定时刻有实际复牌证据。
	NoHalt          TradingStatus = "no_halt"          // 有明确未停牌的依据。
)

// Resumption 记录来源给出的复牌交易日和可选的精确时刻，不用零点补齐日级记录。
type Resumption struct {
	Day model.Date
	At  *model.Instant `json:",omitempty"`
}

// Halt 是 Period[Halt] 内的正式停复牌或无停牌依据。
// Interval 为空表示整日，非空表示同一交易日内左闭右开的已确认区间。
type Halt struct {
	Status   TradingStatus // 只接受 Halted 或 NoHalt。
	Reason   string
	Interval *model.TimeRange `json:",omitempty"`
	Expected *Resumption      `json:",omitempty"`
	Actual   *Resumption      `json:",omitempty"`
}

func cloneResume(r *Resumption) *Resumption {
	if r == nil {
		return nil
	}
	result := *r
	if r.At != nil {
		at := *r.At
		result.At = &at
	}
	return &result
}

func (v Halt) clone() Halt {
	if v.Interval != nil {
		r := *v.Interval
		v.Interval = &r
	}
	v.Expected = cloneResume(v.Expected)
	v.Actual = cloneResume(v.Actual)
	return v
}

func (v Halt) valid(dates model.DateRange) bool {
	if v.Status == NoHalt {
		return v.Expected == nil && v.Actual == nil && v.Interval == nil
	}
	if v.Status != Halted || strings.TrimSpace(v.Reason) == "" {
		return false
	}
	for _, r := range []*Resumption{v.Expected, v.Actual} {
		if r != nil && (r.Day.Validate() != nil || r.Day < dates.Start || r.At != nil && r.At.Time().IsZero()) {
			return false
		}
	}
	if v.Interval == nil {
		return v.Actual == nil || v.Actual.Day > dates.End
	}
	window := v.Interval
	if dates.Start != dates.End || window.Validate() != nil || !window.Start.Before(window.End) {
		return false
	}
	return v.Actual == nil || v.Actual.Day > dates.End ||
		v.Actual.At != nil && !v.Actual.At.Time().Before(window.End)
}

// HaltTimeline 描述同一稳定身份的停复牌记录。延长和更正沿用原 Key 与首次 Published。
type HaltTimeline struct {
	Scope   Scope
	ID      ID
	Periods []Period[Halt]
}

// Halts 以一个交易场所的日历、上市历史和停复牌记录判断状态。构造后可并发查询。
type Halts struct {
	source  string
	cal     *calendar.Calendar
	history *History
	data    map[Scope]map[ID]series[Halt]
}

// NewHalts 接收调用方有权使用的记录。没有停复牌资料的证券可以提交空的 Periods。
// 不能用行情缺口或成交量生成 NoHalt 或 Halted。
func NewHalts(source string, cal *calendar.Calendar, history *History, inputs []HaltTimeline) (*Halts, error) {
	if cal == nil || history == nil || len(inputs) == 0 {
		return nil, model.ErrInvalidRequest
	}
	info := cal.Info()
	h := &Halts{source: source, cal: cal, history: history, data: make(map[Scope]map[ID]series[Halt])}
	if err := h.meta(info.Dates).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for i, t := range inputs {
		if t.Scope.Market != info.Market || t.Scope.Venue != info.Venue || t.Scope.Asset.Validate() != nil || strings.TrimSpace(string(t.ID)) == "" {
			return nil, fmt.Errorf("timeline %d: %w", i, model.ErrInvalidRequest)
		}
		if h.data[t.Scope] == nil {
			h.data[t.Scope] = make(map[ID]series[Halt])
		}
		if _, exists := h.data[t.Scope][t.ID]; exists {
			return nil, model.NewError(model.ErrData, ErrHistoryConflict)
		}
		rows := slices.Clone(t.Periods)
		for j, p := range rows {
			rows[j].Value = p.Value.clone()
		}
		var versions series[Halt]
		if err := versions.add(rows, Halt.valid); err != nil {
			return nil, fmt.Errorf("timeline %d: %w", i, err)
		}
		h.data[t.Scope][t.ID] = versions
	}
	return h, nil
}

func haltRelevant(p Period[Halt], day model.Date) bool {
	return p.Dates.Contains(day) || p.Value.Expected != nil && p.Value.Expected.Day == day ||
		p.Value.Actual != nil && p.Value.Actual.Day == day
}

// 只核对截止时刻已选中的版本。首次公告可提前给出预计日期，
// 后续证实实际复牌时按该版本的披露范围判断，不能用查询日补证。
func checkResumption(p *Period[Halt], q HaltQuery, zone string) error {
	actual := p.Value.Actual
	if actual == nil {
		return nil
	}
	if actual.At != nil {
		at := actual.At.Time()
		if at.After(q.AsOf) || q.Scope.Asset == model.AssetStock && !stockPointDay(q.Scope.Market, q.Scope.Venue, actual.Day, at) {
			return ErrHistoryConflict
		}
		return nil
	}
	release := p.Published
	if p.Revised != nil {
		release = *p.Revised
	}
	dates, err := release.DatesIn(zone)
	if err != nil {
		return err
	}
	if dates.End < actual.Day {
		return ErrHistoryConflict
	}
	if dates.Start < actual.Day {
		return model.ErrTimeUncertain
	}
	return nil
}

func (h *Halts) eventsFor(q HaltQuery, day model.Date) ([]Period[Halt], error) {
	var events []Period[Halt]
	for _, versions := range h.data[q.Scope][q.ID] {
		if !slices.ContainsFunc(versions, func(p Period[Halt]) bool { return haltRelevant(p, day) }) {
			continue
		}
		p, err := latestPeriod(versions, q.AsOf)
		if err != nil {
			return nil, err
		}
		if p != nil && haltRelevant(*p, day) {
			if err := checkResumption(p, q, h.cal.Info().Zone); err != nil {
				return nil, err
			}
			p.Value = p.Value.clone()
			events = append(events, *p)
		}
	}
	return events, nil
}

// 当日有多次停牌时，区分整日结论和点查。未被区间覆盖的时刻仍需独立证据。
func haltStatus(events []Period[Halt], day calendar.Day, at time.Time) (TradingStatus, error) {
	var full TradingStatus
	var intervals []model.TimeRange
	var resumes []time.Time
	resumed := false
	for _, p := range events {
		v := p.Value
		if r := v.Actual; r != nil && r.Day == day.Date {
			if r.At != nil {
				if err := checkSession(day, r.At.Time()); err != nil {
					return TradingUnknown, err
				}
				if at.IsZero() {
					resumes = append(resumes, r.At.Time())
				}
			}
			if at.IsZero() || r.At != nil && r.At.Time().Equal(at) {
				resumed = true
			}
		}
		if !p.Dates.Contains(day.Date) {
			continue
		}
		if v.Interval == nil {
			if full != "" {
				return TradingUnknown, ErrHistoryConflict
			}
			full = v.Status
			continue
		}
		for _, boundary := range []time.Time{v.Interval.Start, v.Interval.End.Add(-time.Nanosecond)} {
			if err := checkSession(day, boundary); err != nil {
				return TradingUnknown, err
			}
		}
		intervals = append(intervals, *v.Interval)
	}
	if full != "" && len(intervals) > 0 || full == Halted && resumed {
		return TradingUnknown, ErrHistoryConflict
	}
	slices.SortFunc(intervals, func(a, b model.TimeRange) int { return a.Start.Compare(b.Start) })
	inside := false
	for i, r := range intervals {
		if i > 0 && r.Start.Before(intervals[i-1].End) {
			return TradingUnknown, ErrHistoryConflict
		}
		// 日摘要没有点查时刻，也要核对已知的精确复牌时刻是否落入另一段停牌。
		if slices.ContainsFunc(resumes, r.Contains) {
			return TradingUnknown, ErrHistoryConflict
		}
		if r.Contains(at) {
			inside = true
		}
	}
	switch {
	case inside && resumed:
		return TradingUnknown, ErrHistoryConflict
	case inside:
		return Halted, nil
	case at.IsZero() && len(intervals) > 0:
		return IntradayHalt, nil
	case resumed:
		return Resumed, nil
	case full != "":
		return full, nil
	default:
		return TradingUnknown, model.ErrNotCovered
	}
}

// 使用交易日的场次，不用本机自然日判定跨午夜的盘中记录。
func checkSession(day calendar.Day, at time.Time) error {
	_, ok, err := day.SessionAt(at)
	if err != nil {
		return err
	}
	if !ok {
		return ErrHistoryConflict
	}
	return nil
}
