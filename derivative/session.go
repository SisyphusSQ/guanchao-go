package derivative

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// Night 表示实际夜盘连续交易。集合竞价和日盘可分别用 calendar 对应的场次类型。
const Night calendar.SessionKind = "night"

// Suspension 记录通知明确取消的时间段及原因。该区间不属于任何可交易场次。
type Suspension struct {
	Period model.TimeRange
	Reason string
}

// SessionDay 给出某个交易日的整版安排。跨午夜、跨周末场次直接放在所属交易日内。
// 休市、修订和竞价沿用 calendar.Day 的定义。每个交易日的不同版本须有不同 Version。
type SessionDay struct {
	calendar.Day
	Suspensions []Suspension `json:",omitempty"`
}

// Schedule 为一个场所、资产和品种提供有来源依据的实际场次。Dates 限定交易日范围。
// 时段按绝对时刻提供，可从范围首个交易日之前的自然日开始。
type Schedule struct {
	Market       model.Market
	Venue        model.Venue
	Asset        model.AssetClass
	Product      string
	SessionGroup string `json:",omitempty"`
	Zone         string
	Dates        model.DateRange
	Days         []SessionDay
}

// SessionQuery 以已定位的具体合约和原始时刻反查交易日，AsOf 决定使用哪一版通知。
type SessionQuery struct {
	Key  Key
	At   model.Instant
	AsOf time.Time
}

// Session 保留原始时刻、场所时区、所属交易日、命中场次和当日生效的合约规格。
type Session struct {
	Specification
	Time              model.TradingTime
	Period            calendar.Session
	Version           string
	SchedulePublished model.Publication
	Revised           *model.Publication `json:",omitempty"`
	Reason            string             `json:",omitempty"`
}

// ErrSuspended 表示时刻落在明示的停盘区间内，可从 ContractError 读取原因和版本。
var ErrSuspended = fmt.Errorf("session suspended: %w", calendar.ErrOutsideSession)

type schedule struct {
	cal     *calendar.Calendar
	windows []window
	first   map[model.Date][]time.Time
}

// 前缀最晚结束时刻用于反查有交叠的修订版本，无需猜测距离交易日的天数。
type window struct {
	date       model.Date
	version    string
	session    calendar.Session
	suspension string
	latestEnd  time.Time
}

func newSchedule(source string, v Schedule) (*schedule, error) {
	info := calendar.Info{Market: v.Market, Venue: v.Venue, Zone: v.Zone, Source: source, Dates: v.Dates, Method: model.MethodCustom, Origin: model.OriginRaw}
	type revision struct {
		date    model.Date
		version string
	}
	seen := make(map[revision]SessionDay)
	var days []calendar.Day
	s := &schedule{first: make(map[model.Date][]time.Time)}
	for _, d := range v.Days {
		if d.Status != calendar.Unpublished && strings.TrimSpace(d.Version) == "" {
			return nil, model.ErrInvalidRequest
		}
		k := revision{d.Date, d.Version}
		if old, ok := seen[k]; ok {
			if !reflect.DeepEqual(old, d) {
				return nil, &calendar.DayError{Date: d.Date, Err: calendar.ErrConflict}
			}
			continue
		}
		seen[k] = d
		days = append(days, d.Day)
		var spans []window
		for _, p := range d.Sessions {
			spans = append(spans, window{date: d.Date, version: d.Version, session: p})
		}
		for _, pause := range d.Suspensions {
			if pause.Period.Validate() != nil || pause.Period.Start.Equal(pause.Period.End) || strings.TrimSpace(pause.Reason) == "" || d.Status == calendar.Unpublished {
				return nil, &calendar.DayError{Date: d.Date, Err: model.ErrInvalidRequest}
			}
			spans = append(spans, window{date: d.Date, version: d.Version, session: calendar.Session{Period: pause.Period}, suspension: pause.Reason})
		}
		slices.SortFunc(spans, compareWindow)
		for _, w := range spans {
			if w.suspension == "" {
				s.first[d.Date] = append(s.first[d.Date], w.session.Period.Start)
				break
			}
		}
		for i := 1; i < len(spans); i++ {
			if spans[i].session.Period.Start.Before(spans[i-1].session.Period.End) {
				return nil, &calendar.DayError{Date: d.Date, Err: calendar.ErrConflict}
			}
		}
		s.windows = append(s.windows, spans...)
	}
	cal, err := calendar.New(info, days)
	if err != nil {
		return nil, err
	}
	s.cal = cal
	for day, times := range s.first {
		slices.SortFunc(times, time.Time.Compare)
		s.first[day] = slices.CompactFunc(times, time.Time.Equal)
	}
	slices.SortFunc(s.windows, compareWindow)
	var latest time.Time
	for i, w := range s.windows {
		if w.session.Period.End.After(latest) {
			latest = w.session.Period.End
		}
		s.windows[i].latestEnd = latest
	}
	return s, nil
}

func compareWindow(a, b window) int { return a.session.Period.Start.Compare(b.session.Period.Start) }

func (s *schedule) locate(q SessionQuery) (Session, error) {
	at := q.At.Time()
	zone := s.cal.Info().Zone
	end := sort.Search(len(s.windows), func(i int) bool { return s.windows[i].session.Period.Start.After(at) })
	var hit *window
	var day calendar.Day
	var unpublished error
	for i := end - 1; i >= 0 && s.windows[i].latestEnd.After(at); i-- {
		w := &s.windows[i]
		if !w.session.Period.Contains(at) {
			continue
		}
		selected, err := s.cal.Lookup(w.date, q.AsOf)
		if errors.Is(err, calendar.ErrUnpublished) {
			// 后来才公布的其他日期安排不能使先前已确认的场次失效。
			unpublished = &ContractError{Key: q.Key, Date: w.date, Err: err}
			continue
		}
		if err != nil {
			return Session{}, &ContractError{Key: q.Key, Date: w.date, Err: err}
		}
		if selected.Version != w.version {
			continue
		}
		if hit != nil {
			return Session{}, &ContractError{Key: q.Key, Date: w.date, Err: calendar.ErrConflict}
		}
		hit, day = w, selected
	}
	if hit == nil {
		if unpublished != nil {
			return Session{}, unpublished
		}
		// 自然日仅用于区分日历缺口与已知的场外时间，不将其当作命中的交易日。
		local, err := model.DateAt(at, zone)
		if err != nil {
			return Session{}, err
		}
		d, err := s.cal.Lookup(local, q.AsOf)
		if err != nil {
			return Session{}, &ContractError{Key: q.Key, Err: err}
		}
		cause := calendar.ErrOutsideSession
		if d.Status == calendar.Open && len(d.Sessions) == 0 {
			cause = calendar.ErrSessions
		}
		return Session{}, &ContractError{Key: q.Key, Version: d.Version, Reason: d.Reason, Err: &calendar.DayError{Date: local, Err: cause}}
	}
	if hit.suspension != "" {
		return Session{}, &ContractError{Key: q.Key, Date: day.Date, Version: day.Version, Reason: hit.suspension, Err: ErrSuspended}
	}
	return Session{Time: model.TradingTime{At: q.At, Zone: zone, TradingDay: day.Date}, Period: hit.session,
		Version: day.Version, SchedulePublished: day.Published, Revised: day.Revised, Reason: day.Reason}, nil
}

// Session 按真实时段反查交易日，用该交易日检查上市期限和合同规格。
// 休市、取消、无规则及无法判断交易日时返回可识别的错误，不填补猜测值。
func (c *Catalog) Session(ctx context.Context, q SessionQuery) (Session, error) {
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	if _, err := q.describe(); err != nil {
		return Session{}, err
	}
	k := q.Key
	if k.Kind == Continuous {
		return Session{}, &ContractError{Key: k, Err: ErrContinuous}
	}
	contract, ok := c.contracts[k]
	if !ok {
		return Session{}, &ContractError{Key: k, Err: model.ErrCodeNotFound}
	}
	visible, err := contract.Published.VisibleAt(q.AsOf)
	if err != nil {
		return Session{}, &ContractError{Key: k, Err: err}
	}
	if !visible {
		return Session{}, &ContractError{Key: k, Err: calendar.ErrUnpublished}
	}
	s := c.schedules[contract.product()]
	if s == nil {
		return Session{}, &ContractError{Key: k, Err: calendar.ErrSessions}
	}
	hit, err := s.locate(q)
	if err != nil {
		return Session{}, err
	}
	day := hit.Time.TradingDay
	if !contract.active(day) {
		return Session{}, &ContractError{Key: k, Date: day, Err: ErrInactive}
	}
	hit.Specification, err = c.spec(contract, day, q.AsOf)
	if err != nil {
		return Session{}, &ContractError{Key: k, Date: day, Err: err}
	}
	return hit, nil
}
