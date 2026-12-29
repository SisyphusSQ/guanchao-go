// Package calendar 按市场、场所、时区和已发布版本解释交易日与场次。
// 日历只使用调用方提供的记录，不从星期、成交量或证券停牌推断开休市。
package calendar

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// Info 标明一个场所的日历来源和声明范围。范围内缺失的日期仍为缺口。
type Info struct {
	Market model.Market
	Venue  model.Venue
	Zone   string
	Source string
	Method model.Method
	Origin model.Origin
	Dates  model.DateRange
}

// Status 表示整个交易场所当日的状态，零值不代表休市。
type Status string

const (
	// Open 表示有交易安排，可能尚无可用场次明细。
	Open Status = "open"
	// Weekend 由来源明确标为周末休市。
	Weekend Status = "weekend"
	// Holiday 由来源明确标为节假日休市。
	Holiday Status = "holiday"
	// TemporaryClosure 表示临时全天休市，须保留依据。
	TemporaryClosure Status = "temporary_closure"
	// Closed 表示有休市依据但没有更细的分类。
	Closed Status = "closed"
	// Unpublished 表示来源明确标记尚未发布该日安排。
	Unpublished Status = "unpublished"
)

// SessionKind 描述场次用途。允许场所另行定义其他有据可查的类别。
type SessionKind string

const (
	// OpeningAuction 是开盘集合竞价。
	OpeningAuction SessionKind = "opening_auction"
	// Continuous 是连续交易。
	Continuous SessionKind = "continuous"
	// ClosingAuction 是收盘集合竞价。
	ClosingAuction SessionKind = "closing_auction"
	// AfterHours 是盘后交易。
	AfterHours SessionKind = "after_hours"
)

// Session 表示左闭右开的绝对时间段。所属交易日由 Day 指定，允许跨自然日。
type Session struct {
	Kind   SessionKind
	Period model.TimeRange
}

// Day 是某个交易日期的一版安排。Version 可用公开通知编号或文件版本。
// 修订保留首次公开时间，另填 Revised。临时调整时 Reason 说明调整依据。
type Day struct {
	Date      model.Date
	Status    Status
	Version   string
	Published model.Publication
	Revised   *model.Publication `json:",omitempty"`
	Reason    string             `json:",omitempty"`
	Sessions  []Session          `json:",omitempty"`
}

// Calendar 保存创建时的快照，可并发查询。
type Calendar struct {
	info  Info
	days  map[model.Date][]Day
	dates []model.Date
}

var (
	// ErrOutside 表示日期超出日历声明的范围。
	ErrOutside = fmt.Errorf("outside calendar: %w", model.ErrNotCovered)
	// ErrGap 表示范围内没有该日期的记录。
	ErrGap = fmt.Errorf("missing calendar day: %w", model.ErrNotCovered)
	// ErrUnpublished 表示截至指定时刻尚无可见安排。
	ErrUnpublished = fmt.Errorf("calendar not yet published: %w", model.ErrNotCovered)
	// ErrSessions 表示确知开市但没有已确认的场次。
	ErrSessions = fmt.Errorf("session times unknown: %w", model.ErrNotCovered)
	// ErrConflict 表示同一日的可见版本冲突，或同一版本的场次互相重叠。
	ErrConflict = errors.New("conflicting calendar evidence")
	// ErrOutsideSession 表示已知的场次均不包含指定时刻。
	ErrOutsideSession = errors.New("outside trading sessions")
)

// DayError 定位日历中需要补证或修正的日期。
type DayError struct {
	Date model.Date
	Err  error
}

func (e *DayError) Error() string { return fmt.Sprintf("calendar %s: %v", e.Date, e.Err) }

// Unwrap 支持 errors.Is 识别具体原因。
func (e *DayError) Unwrap() error { return e.Err }

func clonePublication(p model.Publication) model.Publication {
	if p.At != nil {
		at := *p.At
		p.At = &at
	}
	return p
}

func (d Day) clone() Day {
	d.Published = clonePublication(d.Published)
	if d.Revised != nil {
		r := clonePublication(*d.Revised)
		d.Revised = &r
	}
	d.Sessions = slices.Clone(d.Sessions)
	return d
}

func (d Day) times() model.VersionTimes {
	return model.VersionTimes{Effective: d.Date, Published: d.Published, Revised: d.Revised}
}

func (d Day) validate() error {
	switch d.Status {
	case Open:
		for i, s := range d.Sessions {
			if s.Kind == "" || s.Period.Validate() != nil || s.Period.Start.Equal(s.Period.End) {
				return model.ErrInvalidTime
			}
			if i > 0 && s.Period.Start.Before(d.Sessions[i-1].Period.End) {
				return ErrConflict
			}
		}
	case Weekend, Holiday, Closed, TemporaryClosure, Unpublished:
		if len(d.Sessions) != 0 {
			return ErrConflict
		}
		if d.Status == TemporaryClosure && d.Reason == "" {
			return model.ErrData
		}
	default:
		return model.ErrData
	}
	return nil
}

// New 接收逐日安排并独立保存。缺日、多次修订和日期级披露在查询时按截止时刻判断。
// 传入的场次可以乱序，但同一版的实际交易时段不能重叠。
func New(info Info, days []Day) (*Calendar, error) {
	if err := model.ValidateMarketVenue(info.Market, info.Venue); err != nil {
		return nil, err
	}
	if _, err := model.DateAt(time.Unix(0, 0), info.Zone); err != nil {
		return nil, err
	}
	if err := info.meta(info.Dates).Validate(); err != nil {
		return nil, err
	}
	c := &Calendar{info: info, days: make(map[model.Date][]Day)}
	for _, input := range days {
		if err := input.Date.Validate(); err != nil {
			return nil, err
		}
		if !info.Dates.Contains(input.Date) {
			return nil, &DayError{input.Date, ErrOutside}
		}
		d := input.clone()
		slices.SortFunc(d.Sessions, func(a, b Session) int { return a.Period.Start.Compare(b.Period.Start) })
		if err := d.validate(); err != nil {
			return nil, &DayError{d.Date, err}
		}
		versions, declared := c.days[d.Date]
		if !declared {
			c.dates = append(c.dates, d.Date)
			c.days[d.Date] = nil
		}
		// 未发布是缺少安排的标记，不是一版可以覆盖真实通知的安排。
		if d.Status == Unpublished {
			continue
		}
		if !slices.ContainsFunc(versions, func(v Day) bool { return reflect.DeepEqual(v, d) }) {
			c.days[d.Date] = append(versions, d)
		}
	}
	slices.Sort(c.dates)
	return c, nil
}

// Info 返回日历的场所、时区、来源和声明范围。
func (c *Calendar) Info() Info { return c.info }

// Lookup 按公开时间选择该日安排。日期精度不足时保留 model.ErrTimeUncertain。
func (c *Calendar) Lookup(date model.Date, asOf time.Time) (Day, error) {
	if err := date.Validate(); err != nil {
		return Day{}, err
	}
	if asOf.IsZero() {
		return Day{}, model.ErrInvalidTime
	}
	d, err := c.lookup(date, asOf)
	if err != nil {
		return Day{}, &DayError{date, err}
	}
	return d.clone(), nil
}

func (c *Calendar) lookup(date model.Date, asOf time.Time) (Day, error) {
	if !c.info.Dates.Contains(date) {
		return Day{}, ErrOutside
	}
	rows, declared := c.days[date]
	if !declared {
		return Day{}, ErrGap
	}
	if len(rows) == 0 {
		return Day{}, ErrUnpublished
	}
	times := make([]model.VersionTimes, len(rows))
	var first *model.Publication
	for i, row := range rows {
		times[i] = row.times()
		if len(rows) == 1 {
			continue
		}
		visible, err := times[i].VisibleAt(asOf)
		if err != nil {
			return Day{}, err
		}
		if !visible {
			continue
		}
		// 独立声明不能仅因发布日期较晚就撤销另一份安排。
		// 修订链必须保留相同的首次公开时间。
		if first != nil && !reflect.DeepEqual(*first, row.Published) {
			return Day{}, ErrConflict
		}
		first = &rows[i].Published
	}
	idx, err := model.LatestKnown(times, asOf)
	if errors.Is(err, model.ErrVersionConflict) || errors.Is(err, model.ErrTimeUncertain) && len(rows) > 1 {
		return Day{}, errors.Join(ErrConflict, err)
	}
	if err != nil {
		return Day{}, err
	}
	if idx < 0 {
		return Day{}, ErrUnpublished
	}
	return rows[idx], nil
}

// Previous 查向前最近的开市日。include 为真时先判断给定日期。
func (c *Calendar) Previous(date model.Date, include bool, asOf time.Time) (Day, error) {
	return c.adjacent(date, include, -1, asOf)
}

// Next 查向后最近的开市日。遇缺口即停止，不跨过状态未知的日期。
func (c *Calendar) Next(date model.Date, include bool, asOf time.Time) (Day, error) {
	return c.adjacent(date, include, 1, asOf)
}

func (c *Calendar) adjacent(date model.Date, include bool, step int, asOf time.Time) (Day, error) {
	if err := date.Validate(); err != nil {
		return Day{}, err
	}
	if !c.info.Dates.Contains(date) {
		return Day{}, &DayError{date, ErrOutside}
	}
	for {
		if include {
			d, err := c.Lookup(date, asOf)
			if err != nil || d.Status == Open {
				return d, err
			}
		}
		include = true
		next, err := date.AddDays(step)
		if err != nil {
			return Day{}, &DayError{date, ErrOutside}
		}
		date = next
	}
}

// SessionAt 判断时刻是否落在本交易日的一个已知场次。休市或场间休息返回 false。
func (d Day) SessionAt(at time.Time) (Session, bool, error) {
	if at.IsZero() {
		return Session{}, false, model.ErrInvalidTime
	}
	switch d.Status {
	case Weekend, Holiday, Closed, TemporaryClosure:
		return Session{}, false, nil
	case Unpublished:
		return Session{}, false, ErrUnpublished
	case Open:
		if len(d.Sessions) == 0 {
			return Session{}, false, ErrSessions
		}
	default:
		return Session{}, false, ErrGap
	}
	for _, s := range d.Sessions {
		if s.Period.Contains(at) {
			return s, true, nil
		}
	}
	return Session{}, false, nil
}

// TradingTime 在指定交易日的已发布场次中核实原始时刻，保留偏移、场所时区及交易日。
// 跨午夜时不由自然日加一天来猜所属交易日。
func (c *Calendar) TradingTime(date model.Date, at model.Instant, asOf time.Time) (model.TradingTime, error) {
	d, err := c.Lookup(date, asOf)
	if err != nil {
		return model.TradingTime{}, err
	}
	_, ok, err := d.SessionAt(at.Time())
	if err != nil {
		return model.TradingTime{}, err
	}
	if !ok {
		return model.TradingTime{}, &DayError{date, ErrOutsideSession}
	}
	return model.TradingTime{At: at, Zone: c.info.Zone, TradingDay: date}, nil
}
