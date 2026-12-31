package macro

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// CalendarQuery 用指定时区的日期闭区间筛选。经济体和指标留空时保留所有已载入的事件。
type CalendarQuery struct {
	Zone      string
	Dates     model.DateRange
	AsOf      time.Time
	Market    model.Market
	Region    string
	Indicator Indicator
}

func (q CalendarQuery) describe() (guanchao.Scope, error) {
	if q.Dates.Validate() != nil || q.AsOf.IsZero() || q.Market != "" && (model.Coverage{Market: q.Market}).Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if _, err := model.DateAt(q.AsOf, q.Zone); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: "GLOBAL", Granularity: "event", Dates: &q.Dates}, nil
}

// CalendarEntry 只返回已知通知、预期和前值。Releases 为可确认公开的目录版本，首项是初次公布。
// 公布后按首次实际公布时间定位。此前按最近已知的计划时间定位，包括已取消或延期未定的原计划。
// 已取消事件不恢复成已发布。其观察值随后由其他报告披露时改列 OtherReleases。
// 只有日期时 LocalTime 为空，LocalDates 覆盖所有可能的当地日期。
type CalendarEntry struct {
	Event
	Publisher, ReleaseZone  string
	Period                  model.DateRange
	Status                  EventStatus
	Releases, OtherReleases []Release
	Anchor                  model.Publication
	Zone                    string
	LocalDates              model.DateRange
	LocalTime               *time.Time
	BoundaryUncertain       bool
}

// CalendarEndpoint 查询自有日历中已公布的版本和已知计划。
func CalendarEndpoint() *guanchao.Endpoint[CalendarQuery, CalendarEntry] {
	ep := *calendarEndpoint
	return &ep
}

var calendarEndpoint = guanchao.NewEndpoint[CalendarQuery, CalendarEntry]("macro.calendar", CalendarQuery.describe)

type calendarProvider struct{ c *Calendar }

func (p calendarProvider) FetchPage(ctx context.Context, q CalendarQuery, cursor string) (guanchao.Page[CalendarEntry], error) {
	if cursor != "" {
		return guanchao.Page[CalendarEntry]{}, guanchao.ErrCursor
	}
	r, err := p.c.lookup(ctx, q)
	return guanchao.Page[CalendarEntry]{Result: r}, err
}

// Register 向客户端登记仅供本机使用的自有经济事件。
func (c *Calendar) Register(client *guanchao.Client) error {
	return c.RegisterFor(client, guanchao.Local)
}

// RegisterFor 为自有日历及关联的发布、预期和前值声明获准的使用环境。
// GLOBAL 仅表示允许合并查询多个经济体。日历登记不开放序列端点。
func (c *Calendar) RegisterFor(client *guanchao.Client, env guanchao.Environment) error {
	if c == nil || c.catalog == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(client, CalendarEndpoint(), c.catalog.source, model.MethodCustom,
		[]guanchao.Scope{{Market: "GLOBAL", Granularity: "event"}}, calendarProvider{c}, env)
}

// Lookup 查询按用户当地日期排序的事件。日期级证据可能使单日筛选不确定，
// 此时返回 BoundaryUncertain，不能据此断言确切公布日。
func (c *Calendar) Lookup(ctx context.Context, q CalendarQuery) (model.Result[CalendarEntry], error) {
	r, err := c.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}

func (c *Calendar) lookup(ctx context.Context, q CalendarQuery) (model.Result[CalendarEntry], error) {
	var out model.Result[CalendarEntry]
	if c == nil || c.catalog == nil {
		return out, model.ErrInvalidRequest
	}
	scope, err := q.describe()
	if err != nil {
		return out, err
	}
	loc, err := time.LoadLocation(q.Zone)
	if err != nil {
		return out, model.ErrInvalidTime
	}
	out.Meta = c.catalog.meta(scope.Market, q.Dates)
	out.Meta.Method = model.MethodCustom
	for i, e := range c.events {
		if err := ctx.Err(); err != nil {
			return model.Result[CalendarEntry]{}, err
		}
		if q.Market != "" && q.Market != e.Key.Market || q.Region != "" && q.Region != e.Key.Region ||
			q.Indicator != "" && q.Indicator != e.Key.Indicator {
			continue
		}
		v, matches, err := e.visible(c.catalog.data[e.Key], q, loc)
		if err != nil {
			out.Failures = append(out.Failures, model.Failure{Object: fmt.Sprintf("event.%d", i+1), Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, err)})
		}
		if matches {
			out.Records = append(out.Records, model.Record[CalendarEntry]{Value: v})
		}
	}
	slices.SortFunc(out.Records, func(x, y model.Record[CalendarEntry]) int {
		a, b := x.Value, y.Value
		if d := cmp.Compare(a.LocalDates.Start, b.LocalDates.Start); d != 0 {
			return d
		}
		switch {
		case a.LocalTime != nil && b.LocalTime != nil:
			if d := a.LocalTime.Compare(*b.LocalTime); d != 0 {
				return d
			}
		case a.LocalTime != nil:
			return -1
		case b.LocalTime != nil:
			return 1
		}
		return cmp.Compare(a.ID, b.ID)
	})
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	default:
		out.Completeness = model.Partial
	}
	return out, nil
}

func (q CalendarQuery) window(p model.Publication) (model.DateRange, bool, error) {
	if p == (model.Publication{}) {
		return model.DateRange{}, false, nil
	}
	days, err := p.DatesIn(q.Zone)
	return days, days.Start <= q.Dates.End && days.End >= q.Dates.Start, err
}

func (e Event) visible(s sequence, q CalendarQuery, loc *time.Location) (CalendarEntry, bool, error) {
	v := CalendarEntry{Event: Event{ID: e.ID, Key: e.Key, End: e.End}, Publisher: s.Publisher, ReleaseZone: s.Zone, Zone: q.Zone}
	// 通知的知悉时间与预定时间分别判断。日期尚不确定时保留可证实的旧计划。
	var pending error
	var possible bool
	for _, n := range e.Notices {
		known, err := n.Known.VisibleAt(q.AsOf)
		if err != nil {
			_, hit, windowErr := q.window(n.Planned)
			possible = hit
			pending = errors.Join(err, windowErr)
		}
		if !known {
			break
		}
		v.Notices = append(v.Notices, n.clone())
		v.Status = n.Status
		if n.Planned != (model.Publication{}) {
			v.Anchor = copyPublication(n.Planned)
		}
	}
	// 用首次可见的发布定位事件。更正不能把该事件移动到更正当天。
	for _, r := range s.byEnd[e.End] {
		known, err := r.Published.VisibleAt(q.AsOf)
		if err != nil {
			if v.Status != Canceled && len(v.Releases) == 0 {
				_, hit, windowErr := q.window(r.Published)
				possible = possible || hit
				pending = errors.Join(pending, windowErr)
			}
			pending = errors.Join(pending, err)
		}
		if !known {
			break
		}
		if v.Status == Canceled {
			v.OtherReleases = append(v.OtherReleases, r.clone())
			continue
		}
		v.Releases = append(v.Releases, r.clone())
		if len(v.Releases) == 1 {
			v.Anchor = copyPublication(r.Published)
			v.Status = Released
		} else {
			v.Status = Revised
		}
	}
	days, hit, err := q.window(v.Anchor)
	if err != nil {
		return CalendarEntry{}, false, err
	}
	if !hit {
		if possible {
			return CalendarEntry{}, false, pending
		}
		return CalendarEntry{}, false, nil
	}
	end, _ := time.Parse(time.DateOnly, string(e.End))
	v.Period = (Query{Key: e.Key}).period(end)
	v.LocalDates = days
	v.BoundaryUncertain = v.LocalDates.Start < q.Dates.Start || v.LocalDates.End > q.Dates.End
	if v.Anchor.At != nil {
		t := v.Anchor.At.Time().In(loc)
		v.LocalTime = &t
	}
	for i, list := range [][]Indication{e.Expectations, e.Previous} {
		target := &v.Expectations
		if i == 1 {
			target = &v.Previous
		}
		for _, x := range list {
			known, err := x.Published.VisibleAt(q.AsOf)
			if err != nil {
				pending = errors.Join(pending, err)
			}
			if known {
				*target = append(*target, x.clone())
			}
		}
	}
	values := v.Releases
	if v.Status == Canceled {
		values = v.OtherReleases
	}
	if len(values) > 0 && values[len(values)-1].Value.Number == nil {
		pending = errors.Join(pending, ErrMissingValue)
	}
	return v, true, pending
}
