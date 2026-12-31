package flow

import (
	"context"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (o *Observations[T]) knownPoints(point func(T) FlowPoint) map[FlowPoint]bool {
	seen := make(map[FlowPoint]bool)
	for _, r := range o.Result.Records {
		seen[point(r.Value).key()] = true
	}
	for _, g := range o.Gaps {
		seen[g.Point.key()] = true
	}
	return seen
}

func (o *Observations[T]) expect(p FlowPoint, known map[FlowPoint]bool, reason error) {
	o.Expected++
	if !known[p.key()] {
		o.gap(p, reason)
	}
}

// audit 不将场间休息计入分钟缺口，不按接收到的交易日推测来源完整性。
func (r *SecurityFlowReport) audit(ctx context.Context, q SecurityFlowQuery) error {
	known := r.knownPoints(func(v SecurityFlow) FlowPoint { return v.Raw.Point })
	dailyPublished := make(map[model.Date]time.Time)
	for i, record := range r.Result.Records {
		row := record.Value
		p := row.Raw.Point
		def := row.Raw.Definition
		first := r.Result.Records[0]
		if row.Net == nil {
			if row.Money.Net != nil {
				r.gap(p, ErrFlowConflict)
			} else {
				r.gap(p, model.ErrNotCovered)
			}
		}
		if i > 0 && (def != first.Value.Raw.Definition || row.Raw.Evidence.Publisher != first.Value.Raw.Evidence.Publisher || record.Meta.Source != first.Meta.Source) {
			r.gap(p, ErrFlowMethod)
		}
		if at := row.Raw.Evidence.Published.At; q.Frequency == Daily && at != nil {
			dailyPublished[p.Date] = at.Time()
		}
		if q.Frequency == Snapshot && q.Calendar != nil {
			d, err := q.Calendar.Lookup(p.Date, q.AsOf)
			if err != nil {
				r.gap(p, err)
			} else if d.Status != calendar.Open {
				r.gap(p, calendar.ErrOutsideSession)
			}
		}
	}
	if q.Frequency == Snapshot {
		return nil
	}
	if q.Calendar == nil {
		r.gap(FlowPoint{Date: q.Dates.Start}, ErrFlowSchedule)
		return nil
	}
	r.ScheduleKnown = true
	expected := make(map[FlowPoint]bool)
	unknown := make(map[model.Date]bool)
	add := func(p FlowPoint) {
		expected[p.key()] = true
		r.expect(p, known, model.ErrNotCovered)
	}
	for date := q.Dates.Start; ; {
		if err := ctx.Err(); err != nil {
			return err
		}
		day, err := q.Calendar.Lookup(date, q.AsOf)
		switch {
		case err != nil:
			r.gap(FlowPoint{Date: date}, err)
			unknown[date] = true
		case day.Status != calendar.Open:
		case q.Frequency == Daily:
			p := FlowPoint{Date: date}
			add(p)
			// 仅核对已选中的日值版本。提前发布的记录可查，不能作为完整日值汇总。
			if at, ok := dailyPublished[date]; ok && len(day.Sessions) > 0 && at.Before(day.Sessions[len(day.Sessions)-1].Period.End) {
				r.gap(p, model.ErrInvalidTime)
			}
		case len(day.Sessions) == 0:
			r.gap(FlowPoint{Date: date}, calendar.ErrSessions)
			unknown[date] = true
		default:
			for _, session := range day.Sessions {
				t := session.Period
				start, _ := model.DateAt(t.Start, q.Calendar.Info().Zone)
				end, _ := model.DateAt(t.End.Add(-time.Nanosecond), q.Calendar.Info().Zone)
				if start != date || end != date || !t.Start.Equal(t.Start.Truncate(time.Minute)) || !t.End.Equal(t.End.Truncate(time.Minute)) {
					r.gap(FlowPoint{Date: date}, calendar.ErrSessions)
					unknown[date] = true
					continue
				}
				for at := t.Start; at.Before(t.End); at = at.Add(time.Minute) {
					if q.Times == nil || q.Times.Contains(at) {
						add(FlowPoint{Date: date, At: at})
					}
				}
			}
		}
		if date == q.Dates.End {
			break
		}
		date, _ = date.AddDays(1)
	}
	r.ScheduleKnown = len(unknown) == 0
	for _, row := range r.Result.Records {
		p := row.Value.Raw.Point
		if !expected[p.key()] && !unknown[p.Date] {
			r.gap(p, calendar.ErrOutsideSession)
		}
	}
	return nil
}

func (r *SecurityFlowReport) sum() error {
	if !r.ScheduleKnown || len(r.Result.Records) == 0 {
		return nil
	}
	first := r.Result.Records[0].Value.Raw
	def := first.Definition
	if strings.TrimSpace(def.Method) == "" || strings.TrimSpace(def.Criteria) == "" || strings.TrimSpace(def.Direction) == "" {
		return ErrFlowMethod
	}
	var net, turnover Subtotal
	for _, record := range r.Result.Records {
		if err := net.add(record.Value.Net); err != nil {
			return err
		}
		if err := turnover.add(number(record.Value.Turnover)); err != nil {
			return err
		}
	}
	meta := model.Provenance{Source: r.Result.Meta.Source, Method: model.MethodCompute, Origin: model.OriginDerived,
		Precision: r.Result.Meta.Precision, Coverage: r.Result.Meta.Coverage}
	r.Window = &FlowWindow{Meta: meta, Publisher: first.Evidence.Publisher, Definition: def, Net: *net.Known}
	if turnover.Missing == 0 {
		r.Window.Turnover = turnover.Known
	}
	return nil
}
