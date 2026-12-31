package flow

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ConnectQuery 的 Expected 由调用方依据该通道和字段的发布安排提供，填统计截止点。
// NorthCalendar 可选，仅用于核对正式北向季末持仓，须是对应通道的交易日历。
type ConnectQuery struct {
	ConnectRequest
	AsOf          time.Time
	Expected      []FlowPoint
	NorthCalendar *calendar.Calendar
}

// ConnectReport 区分实际覆盖、预期但未取得的记录和已停止公开的字段。
type ConnectReport struct {
	Observations[ConnectRow]
	Request ConnectRequest
	AsOf    time.Time
}

func (q ConnectQuery) schedule() (map[FlowPoint]bool, error) {
	if _, err := q.scope(); err != nil || q.AsOf.IsZero() {
		return nil, model.ErrInvalidRequest
	}
	_, venue, zone := q.Channel.target()
	if c := q.NorthCalendar; c != nil && (!q.Channel.north() || q.Kind != Official || q.Field != ConnectHolding || q.Frequency != Quarterly ||
		c.Info().Venue != venue || c.Info().Zone != zone) {
		return nil, model.ErrInvalidRequest
	}
	if len(q.Expected) == 0 && q.Dates.Start == q.Dates.End && q.Frequency != PerMinute && q.Frequency != Snapshot {
		q.Expected = []FlowPoint{{Date: q.Dates.Start}}
	}
	keys := make(map[FlowPoint]bool)
	for _, p := range q.Expected {
		if !p.valid(q.Frequency, zone) || !q.Dates.Contains(p.Date) || keys[p.key()] {
			return nil, model.ErrInvalidRequest
		}
		keys[p.key()] = true
	}
	return keys, nil
}

func (q ConnectQuery) normalize(v ConnectInput) (ConnectRow, error) {
	row, err := normalizeConnect(v)
	if err != nil {
		return ConnectRow{}, err
	}
	if q.Kind != Official || !q.Channel.north() || q.Field != ConnectHolding || q.Frequency != Quarterly {
		return row, nil
	}
	// 不从日历推算发布时间。无通道日历时只能排除不足五个自然日的明显矛盾。
	earliest, err := v.Point.Date.AddDays(northPublicationTradingDay)
	if err != nil {
		return ConnectRow{}, err
	}
	pub := v.Evidence.Published
	date := pub.Day
	if pub.At != nil {
		date, _ = model.DateAt(pub.At.Time(), "Asia/Shanghai")
	}
	if date < earliest {
		return ConnectRow{}, model.ErrInvalidTime
	}
	if c := q.NorthCalendar; c != nil {
		cutoff, _ := v.Point.Date.AddDays(1)
		for i := range northPublicationTradingDay {
			day, err := c.Next(cutoff, i == 0, q.AsOf)
			if err != nil {
				return ConnectRow{}, err
			}
			cutoff = day.Date
		}
		if date < cutoff {
			return ConnectRow{}, model.ErrInvalidTime
		}
	}
	return row, nil
}

// QueryConnect 只选择显式指定的通道和证据，不回填未披露频率，不计算北向实时净额。
func QueryConnect(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q ConnectQuery) (ConnectReport, error) {
	expected, err := q.schedule()
	if err != nil {
		return ConnectReport{}, err
	}
	q.ID = copyOf(q.ID)
	out := ConnectReport{Request: q.ConnectRequest, AsOf: q.AsOf}
	out.ScheduleKnown = len(expected) > 0
	if err := readObservations(ctx, c, sel, ConnectEndpoint(), "flow.connect", q.ConnectRequest, q.AsOf, &out.Observations, q.normalize); err != nil {
		return out, err
	}
	// 有披露行不等于有数值。成交笔数和仅有额度状态的行没有换算项。
	for _, record := range out.Result.Records {
		if v := record.Value; v.Converted != nil && v.Converted.Normalized.Number == nil {
			out.gap(v.Raw.Point, model.ErrNotCovered)
		}
	}
	known := out.knownPoints(func(v ConnectRow) FlowPoint { return v.Raw.Point })
	for p := range expected {
		reason := error(model.ErrNotCovered)
		if !q.publishedField(p.Date) {
			reason = ErrConnectField
		}
		out.expect(p, known, reason)
	}
	if out.ScheduleKnown {
		for p := range known {
			if !expected[p] {
				out.gap(p, model.ErrInvalidTime)
			}
		}
	} else if len(known) == 0 && !q.publishedField(q.Dates.End) && !q.publishedField(q.Dates.Start) {
		out.gap(FlowPoint{Date: q.Dates.Start}, ErrConnectField)
	}
	err = out.finish()
	return out, err
}
