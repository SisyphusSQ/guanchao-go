package security

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// IPOField 区分新股发行过程中独立披露的日程和数值。
type IPOField string

const (
	IssuePrice     IPOField = "issue_price" // 每股发行价，主币种单位。
	IssuePE        IPOField = "issue_pe"    // 发行市盈率，倍数。
	Subscription   IPOField = "subscription"
	Allotment      IPOField = "allotment" // 摇号或确定配售结果日。
	AllotmentRate  IPOField = "allotment_rate"
	Payment        IPOField = "payment"
	ListingDate    IPOField = "listing_date"
	FirstDayReturn IPOField = "first_day_return" // 首日收盘相对发行价的涨跌幅。
)

// IPOKind 明确区分预告与已证实结果。
type IPOKind string

const (
	IPOPlan   IPOKind = "plan"
	IPOActual IPOKind = "actual"
)

// IPOEvent 是一只证券某轮发行的一个字段版本。Day 为该字段的业务日期。
// 修订保留原 Published，另记 Revised。计划与结果分别建链，不能以计划作实际依据。
type IPOEvent struct {
	Scope     Scope
	ID        ID
	Offering  string
	Field     IPOField
	Kind      IPOKind
	Day       model.Date
	Value     *model.Value `json:",omitempty"`
	Published model.Publication
	Revised   *model.Publication `json:",omitempty"`
	Reference string             `json:",omitempty"`
}

// IPORecord 只包含截止点可知的版本。已知原日发生变化时一并返回。
type IPORecord struct {
	IPOEvent
	OriginalDay model.Date `json:",omitempty"`
}

// IPOCoverage 声明场所发行资料的覆盖闭区间与覆盖声明可用时间。
// Complete 仅在已核实该范围内的公开事件均收录时设置。
type IPOCoverage struct {
	Scope     Scope
	Zone      string // 业务日期所属的场所时区。
	Dates     model.DateRange
	Published model.Publication
	Complete  bool
}

// IPOQuery 以事件业务日查询，Venue、ID 可限定到场所、稳定身份。
type IPOQuery struct {
	Market model.Market
	Venue  model.Venue
	Dates  model.DateRange
	ID     ID
	AsOf   time.Time
}

// IPOCalendar 保存调用方自备的新股发行日历，可并发查询。
type IPOCalendar struct {
	source string
	scopes []Scope
	data   map[Scope]*ipoSchedule
}

type ipoSchedule struct {
	IPOCoverage
	groups [][]Period[IPOEvent]
}

func (e IPOEvent) clone() IPOEvent {
	e.Published = clonePublication(e.Published)
	if e.Revised != nil {
		rev := clonePublication(*e.Revised)
		e.Revised = &rev
	}
	if e.Value != nil {
		v := *e.Value
		if v.Number != nil {
			n := *v.Number
			v.Number = &n
		}
		e.Value = &v
	}
	return e
}

func (e IPOEvent) valid() bool {
	if strings.TrimSpace(string(e.ID)) == "" || strings.TrimSpace(e.Offering) == "" || e.Day.Validate() != nil ||
		e.Kind != IPOPlan && e.Kind != IPOActual {
		return false
	}
	switch e.Field {
	case Subscription, Allotment, Payment, ListingDate:
		return e.Value == nil
	}
	v := e.Value
	if v == nil || v.Validate() != nil {
		return false
	}
	switch e.Field {
	case IssuePrice:
		return v.Unit == model.UnitCurrency && (v.Number == nil || v.Number.Cmp(model.DecimalFromInt(0)) > 0)
	case IssuePE:
		return v.Unit == model.UnitRatio
	case AllotmentRate, FirstDayReturn:
		if e.Kind != IPOActual || v.Unit != model.UnitPercent && v.Unit != model.UnitRatio {
			return false
		}
		if v.Number == nil || e.Field == FirstDayReturn {
			return true
		}
		maxRate := int64(1)
		if v.Unit == model.UnitPercent {
			maxRate = 100
		}
		return v.Number.Cmp(model.DecimalFromInt(0)) >= 0 && v.Number.Cmp(model.DecimalFromInt(maxRate)) <= 0
	}
	return false
}

// NewIPOCalendar 每个场所接收一项覆盖声明。中国内地市场的汇总查询核对沪深北三地。
// 同一场所、证券、发行轮次、字段和计划或实际类型下的记录视作一条版本链。
func NewIPOCalendar(source string, coverage []IPOCoverage, events []IPOEvent) (*IPOCalendar, error) {
	if len(coverage) == 0 {
		return nil, model.ErrInvalidRequest
	}
	c := &IPOCalendar{source: source, data: make(map[Scope]*ipoSchedule)}
	if err := c.meta(model.Coverage{Market: coverage[0].Scope.Market}).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	var cn bool
	for _, span := range coverage {
		s := span.Scope
		if _, err := model.DateAt(time.Unix(0, 0), span.Zone); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		if model.ValidateMarketVenue(s.Market, s.Venue) != nil || s.Asset != model.AssetStock || len(s.label()) > 64 || c.data[s] != nil || span.Dates.Validate() != nil {
			return nil, model.ErrInvalidRequest
		}
		cn = cn || s.Market == model.MarketCN
		span.Published = clonePublication(span.Published)
		c.scopes = append(c.scopes, s)
		c.data[s] = &ipoSchedule{IPOCoverage: span}
	}
	if cn {
		for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
			s := Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock}
			if c.data[s] == nil {
				c.scopes = append(c.scopes, s)
			}
		}
	}
	type eventKey struct {
		scope    Scope
		id       ID
		offering string
		field    IPOField
		kind     IPOKind
	}
	indices := make(map[eventKey]int)
	for i, e := range events {
		span := c.data[e.Scope]
		if span == nil || !e.valid() || !span.Dates.Contains(e.Day) {
			return nil, fmt.Errorf("ipo event %d: %w", i, model.ErrData)
		}
		key := eventKey{e.Scope, e.ID, e.Offering, e.Field, e.Kind}
		n, ok := indices[key]
		if !ok {
			n = len(span.groups)
			indices[key] = n
			span.groups = append(span.groups, nil)
		}
		versions := span.groups[n]
		if slices.ContainsFunc(versions, func(p Period[IPOEvent]) bool { return reflect.DeepEqual(p.Value, e) }) {
			continue
		}
		e = e.clone()
		span.groups[n] = append(versions, Period[IPOEvent]{Value: e, Dates: model.DateRange{Start: e.Day, End: e.Day}, Published: e.Published, Revised: e.Revised})
	}
	return c, nil
}

func (c *IPOCalendar) meta(coverage model.Coverage) model.Provenance {
	return model.Provenance{Source: c.source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: coverage}
}

// Lookup 分别按字段和类型选出已公开版本，再按修订后的日期筛选。
func (c *IPOCalendar) Lookup(ctx context.Context, q IPOQuery) (model.Result[IPORecord], error) {
	if _, err := q.describe(); err != nil {
		return model.Result[IPORecord]{}, err
	}
	r, err := c.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}

func (c *IPOCalendar) lookup(ctx context.Context, q IPOQuery) (model.Result[IPORecord], error) {
	coverage := model.Coverage{Market: q.Market, Dates: &q.Dates}
	out := model.Result[IPORecord]{Meta: c.meta(coverage), Completeness: model.Complete}
	requested, available, onlyMissing := false, false, true
	for _, s := range c.scopes {
		if s.Market != q.Market || q.Venue != "" && s.Venue != q.Venue {
			continue
		}
		if err := ctx.Err(); err != nil {
			return model.Result[IPORecord]{}, err
		}
		requested = true
		span := c.data[s]
		if span == nil || span.Dates.End < q.Dates.Start || span.Dates.Start > q.Dates.End {
			out.Failures = append(out.Failures, stockFailure(s.label(), coverage, model.ErrNotCovered))
			continue
		}
		visible, err := span.Published.VisibleAt(q.AsOf)
		if err != nil {
			onlyMissing = false
			out.Failures = append(out.Failures, stockFailure(s.label(), coverage, err))
			continue
		}
		if !visible || !span.Complete || span.Dates.Start > q.Dates.Start || span.Dates.End < q.Dates.End {
			out.Failures = append(out.Failures, stockFailure(s.label(), coverage, model.ErrNotCovered))
		}
		if !visible {
			continue
		}
		available = true
		localDay, err := model.DateAt(q.AsOf, span.Zone)
		if err != nil {
			return model.Result[IPORecord]{}, err
		}
		for _, versions := range span.groups {
			if err := ctx.Err(); err != nil {
				return model.Result[IPORecord]{}, err
			}
			if q.ID != "" && versions[0].Value.ID != q.ID || !slices.ContainsFunc(versions, func(p Period[IPOEvent]) bool { return q.Dates.Contains(p.Value.Day) }) {
				continue
			}
			item, err := latestPeriod(versions, q.AsOf)
			if err != nil {
				out.Failures = append(out.Failures, stockFailure(s.label(), coverage, err))
				continue
			}
			if item == nil || !q.Dates.Contains(item.Value.Day) {
				continue
			}
			if item.Value.Kind == IPOActual && item.Value.Day > localDay {
				out.Failures = append(out.Failures, stockFailure(s.label(), coverage, ErrHistoryConflict))
				continue
			}
			r := IPORecord{IPOEvent: item.Value.clone()}
			if item.Revised != nil {
				r.OriginalDay = originalDay(versions, r.Day, q.AsOf)
			}
			out.Records = append(out.Records, model.Record[IPORecord]{Value: r})
		}
	}
	if !requested {
		return model.Result[IPORecord]{}, model.ErrUnsupported
	}
	if len(out.Failures) != 0 {
		switch {
		case available:
			out.Completeness = model.Partial
		case onlyMissing:
			out.Completeness = model.NotCovered
			out.Failures = nil
		default:
			out.Completeness = model.Failed
		}
	}
	slices.SortStableFunc(out.Records, func(a, b model.Record[IPORecord]) int { return cmp.Compare(a.Value.Day, b.Value.Day) })
	return out, nil
}

// 多个不同的原日期不能由输入顺序决定。修订版仍保留 Revised 作为变更标志。
func originalDay(versions []Period[IPOEvent], current model.Date, asOf time.Time) model.Date {
	var first model.Date
	for _, v := range versions {
		if v.Revised != nil {
			continue
		}
		if ok, _ := v.Published.VisibleAt(asOf); !ok {
			continue
		}
		if first != "" && first != v.Value.Day {
			return ""
		}
		first = v.Value.Day
	}
	if first == current {
		return ""
	}
	return first
}
