package stock

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/barcalendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// slot 同时记录名义周期和可作为标签的首末交易日。分钟区间按绝对时刻对齐。
type slot struct {
	Window
	first, last model.Date
	sessionEnd  time.Time // 对应 last 的已知末场，缺场次时保持零值。
	closed      bool
}

func (s slot) stamp(label Label) barStamp {
	k := barStamp{label: label, date: s.first}
	if label == EndLabel {
		k.date = s.last
	}
	if times := s.Times; times != nil {
		if label == StartLabel {
			k.at = times.Start.UTC()
		} else {
			k.at = times.End.UTC()
		}
	}
	return k
}

func natural(date model.Date, p Period) (model.DateRange, error) {
	t, err := time.Parse(time.DateOnly, string(date))
	if err != nil {
		return model.DateRange{}, model.ErrInvalidTime
	}
	var start, end time.Time
	if p == Week {
		start = t.AddDate(0, 0, -(int(t.Weekday())+6)%7)
		end = start.AddDate(0, 0, 6)
	} else {
		start = t.AddDate(0, 0, 1-t.Day())
		end = start.AddDate(0, 1, -1)
	}
	span := model.DateRange{Start: model.Date(start.Format(time.DateOnly)), End: model.Date(end.Format(time.DateOnly))}
	return span, span.Validate()
}

func (q BarRequest) calendarRange() (model.DateRange, model.Date, error) {
	dates := q.Dates
	if q.Period.long() {
		first, err := natural(q.Dates.Start, q.Period)
		if err != nil {
			return dates, "", err
		}
		last, err := natural(q.Dates.End, q.Period)
		if err != nil {
			return dates, "", err
		}
		dates.Start, dates.End = first.Start, last.End
	}
	info := q.Calendar.Info()
	today, err := model.DateAt(q.AsOf, info.Zone)
	if err != nil {
		return dates, "", err
	}
	if q.Dates.End > today {
		return dates, "", model.ErrInvalidRequest
	}
	// 周月必须知道整个自然周期的开休市。超出声明边界不以工作日补足。
	if !info.Dates.Contains(dates.Start) || !info.Dates.Contains(dates.End) {
		return dates, "", calendar.ErrOutside
	}
	return dates, today, nil
}

func (b *barReader) walk(ctx context.Context, dates model.DateRange, today model.Date) error {
	q := b.q
	days, conflicts, err := barcalendar.Days(ctx, q.Calendar, dates, q.AsOf, q.Halted)
	if err != nil && len(days.Failures) == 0 {
		return err
	}
	for _, d := range conflicts {
		scope := model.DateRange{Start: d, End: d}
		b.mark(&scope)
		b.fail(scope, "calendar.halt", model.ErrData, &calendar.DayError{Date: d, Err: calendar.ErrConflict})
	}
	for _, f := range days.Failures {
		scope := *f.Coverage.Dates
		b.mark(&scope)
		if scope.Start < q.Dates.Start || scope.End > q.Dates.End {
			// 日历扩展段的异常定位回受影响的首尾周期，底层错误仍保留问题日。
			first, err := natural(scope.Start, q.Period)
			if err != nil {
				return err
			}
			last, err := natural(scope.End, q.Period)
			if err != nil {
				return err
			}
			scope.Start = max(first.Start, q.Dates.Start)
			scope.End = min(last.End, q.Dates.End)
		}
		b.fail(scope, f.Object, f.Err.Kind, f.Err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !q.Period.long() {
		for _, item := range days.Records {
			d := item.Value
			if err := b.minutes(ctx, d, func(s slot) { b.emit(s, false, []slot{s}) }); err != nil {
				return err
			}
		}
		return nil
	}
	for remaining := days.Records; len(remaining) > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		span, err := natural(remaining[0].Value.Date, q.Period)
		if err != nil {
			return err
		}
		bucket := slot{Window: Window{Dates: span}, closed: true}
		var inputs []slot
		clipped := false
		for len(remaining) > 0 && span.Contains(remaining[0].Value.Date) {
			d := remaining[0].Value
			remaining = remaining[1:]
			started, closed := d.Date <= today, d.Date < today
			var sessionEnd time.Time
			if len(d.Sessions) > 0 {
				started = q.AsOf.After(d.Sessions[0].Period.Start)
				sessionEnd = d.Sessions[len(d.Sessions)-1].Period.End
				closed = !q.AsOf.Before(sessionEnd)
			}
			bucket.closed = bucket.closed && closed
			if !started {
				continue
			}
			if !q.Dates.Contains(d.Date) {
				clipped = true
				continue
			}
			if bucket.first == "" {
				bucket.first = d.Date
			}
			bucket.last, bucket.sessionEnd = d.Date, sessionEnd
			switch {
			case b.out.From == Day:
				inputs = append(inputs, slot{Window: Window{Dates: model.DateRange{Start: d.Date, End: d.Date}},
					first: d.Date, last: d.Date, sessionEnd: sessionEnd, closed: closed})
			case b.out.From.width() > 0:
				if err := b.minutes(ctx, d, func(s slot) { inputs = append(inputs, s) }); err != nil {
					return err
				}
			}
		}
		if bucket.first == "" {
			continue
		}
		if clipped {
			b.gap(q.Period, bucket.Window, ErrBarBoundary)
			// 原生周月线无法裁成一个更短区间。合成时可给出有缺口的已知部分。
			if b.out.From == q.Period {
				continue
			}
		}
		if b.out.From == q.Period {
			inputs = []slot{bucket}
		}
		b.emit(bucket, clipped, inputs)
	}
	return nil
}

func (b *barReader) minutes(ctx context.Context, d calendar.Day, emit func(slot)) error {
	day := model.DateRange{Start: d.Date, End: d.Date}
	if len(d.Sessions) == 0 {
		b.mark(&day)
		b.fail(day, "sessions", model.ErrNotCovered, calendar.ErrSessions)
		return nil
	}
	width := b.out.From.width()
	if !b.q.Period.long() {
		width = b.q.Period.width()
	}
	for _, session := range d.Sessions {
		period := session.Period
		for t := period.Start; t.Before(period.End) && t.Before(b.q.AsOf); {
			if err := ctx.Err(); err != nil {
				return err
			}
			end := t.Add(width)
			if period.End.Before(end) {
				end = period.End
			}
			emit(minuteSlot(day, t, end, width, b.q.AsOf))
			t = end
		}
	}
	return nil
}

func minuteSlot(day model.DateRange, start, end time.Time, width time.Duration, asOf time.Time) slot {
	return slot{Window: Window{Dates: day, Times: &model.TimeRange{Start: start, End: end}, Short: end.Sub(start) < width},
		first: day.Start, last: day.End, closed: !asOf.Before(end)}
}
