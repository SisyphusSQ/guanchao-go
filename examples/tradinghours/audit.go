package main

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/subscription"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

type segment struct {
	ID      model.InstrumentID
	Session int
	Day     string
	Phase   string
}

type interval struct {
	segment
	First, Last                                                      time.Time
	Messages, Snapshots                                              uint64
	MaxSilenceMS                                                     int64
	DifferentTradingDay                                              uint64
	ClockAhead, Within100MS, Within1S, Within5S, Over5S, UnknownTime uint64
}

type audit struct {
	loc       *time.Location
	calendars map[model.Venue]*calendar.Calendar
	byKey     map[segment]*interval
	rows      []*interval
}

func newAudit(ids []model.InstrumentID) (*audit, error) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, err
	}
	a := &audit{loc: loc, calendars: map[model.Venue]*calendar.Calendar{}, byKey: map[segment]*interval{}}
	for _, id := range ids {
		if a.calendars[id.Venue] == nil {
			c, err := cn.Plan(id.Venue)
			if err != nil {
				return nil, err
			}
			a.calendars[id.Venue] = c
		}
	}
	return a, nil
}

// 时段按收包时刻查当时可知的场所计划。不能由此断言个股成交或订阅可用。
func (a *audit) phase(id model.InstrumentID, date string, at time.Time) string {
	day, err := a.calendars[id.Venue].Lookup(model.Date(date), at)
	if err != nil {
		return "unknown"
	}
	s, ok, err := day.SessionAt(at)
	if err != nil {
		return "unknown"
	}
	if ok {
		return string(s.Kind) + "@" + s.Period.Start.In(a.loc).Format("15:04")
	}
	if day.Status != calendar.Open {
		return string(day.Status)
	}
	for i, v := range day.Sessions {
		if at.Before(v.Period.Start) {
			if i == 0 {
				return "before_open"
			}
			if v.Kind == calendar.Continuous && day.Sessions[i-1].Kind == calendar.Continuous {
				return "midday_break"
			}
			return "between_sessions@" + day.Sessions[i-1].Period.End.In(a.loc).Format("15:04")
		}
	}
	return "after_close"
}

// 每个会话、上海自然日、标的和接收时段只持有一组计数，不收集报价或盘口内容。
func (a *audit) record(session int, v subscription.Event[realtime.Message]) {
	at := v.Meta.Collected.Time()
	day := at.In(a.loc).Format(time.DateOnly)
	k := segment{ID: v.ID, Session: session, Day: day, Phase: a.phase(v.ID, day, at)}
	p := a.byKey[k]
	if p == nil {
		p = &interval{segment: k, First: at, Last: at}
		a.byKey[k] = p
		a.rows = append(a.rows, p)
	}
	p.Messages++
	if v.Phase == subscription.Snapshot {
		p.Snapshots++
	}
	p.MaxSilenceMS = max(p.MaxSilenceMS, at.Sub(p.Last).Milliseconds())
	p.Last = at
	if v.TradingDay != "" && string(v.TradingDay) != day {
		p.DifferentTradingDay++
	}
	if v.At == nil {
		p.UnknownTime++
		return
	}
	delta := at.Sub(v.At.Time())
	switch {
	case delta < 0:
		p.ClockAhead++
	case delta <= 100*time.Millisecond:
		p.Within100MS++
	case delta <= time.Second:
		p.Within1S++
	case delta <= 5*time.Second:
		p.Within5S++
	default:
		p.Over5S++
	}
}
