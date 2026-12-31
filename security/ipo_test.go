package security_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func schedule(t *testing.T) (security.IPOCoverage, []security.IPOEvent) {
	t.Helper()
	span := security.IPOCoverage{Scope: sz, Zone: "Asia/Shanghai", Dates: model.DateRange{Start: "2024-03-01", End: "2024-03-31"}, Published: model.Publication{Day: "2024-02-25", Zone: "Asia/Shanghai"}, Complete: true}
	var events []security.IPOEvent
	add := func(field security.IPOField, kind security.IPOKind, day model.Date, release string, value *model.Value) {
		events = append(events, security.IPOEvent{Scope: sz, ID: "B", Offering: "one", Field: field, Kind: kind, Day: day, Value: value, Published: model.Publication{At: moment(t, release)}})
	}
	number := func(raw string, unit model.Unit, currency model.Currency) *model.Value {
		v, err := model.ParseValue(raw, unit, currency)
		if err != nil {
			t.Fatal(err)
		}
		return &v
	}
	const first = "2024-03-01T10:00:00"
	add(security.IssuePrice, security.IPOActual, "2024-03-01", first, number("11.07", model.UnitCurrency, "CNY"))
	add(security.IssuePE, security.IPOActual, "2024-03-01", first, number("20", model.UnitRatio, ""))
	add(security.Subscription, security.IPOPlan, "2024-03-04", first, nil)
	add(security.Allotment, security.IPOPlan, "2024-03-05", first, nil)
	add(security.Payment, security.IPOPlan, "2024-03-06", first, nil)
	add(security.ListingDate, security.IPOPlan, "2024-03-08", first, nil)
	delay := events[len(events)-1]
	delay.Day = "2024-03-11"
	delay.Revised = &model.Publication{At: moment(t, "2024-03-07T17:00:00")}
	events = append(events, delay)
	add(security.AllotmentRate, security.IPOActual, "2024-03-05", "2024-03-05T09:00:00", number("0.1%", model.UnitPercent, ""))
	add(security.ListingDate, security.IPOActual, "2024-03-11", "2024-03-11T09:30:00", nil)
	add(security.FirstDayReturn, security.IPOActual, "2024-03-11", "2024-03-11T16:00:00", number("-0.07", model.UnitRatio, ""))
	return span, events
}

func TestIPOVisibleVersions(t *testing.T) {
	span, events := schedule(t)
	c, err := security.NewIPOCalendar("issues", []security.IPOCoverage{span}, events)
	if err != nil {
		t.Fatal(err)
	}
	client := guanchao.NewClient()
	if err := c.Register(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "issues", Method: model.MethodCustom}
	*events[0].Value.Number = model.DecimalFromInt(99)
	ctx := context.Background()
	q := security.IPOQuery{Market: "CN", Venue: sz.Venue, Dates: span.Dates, ID: "B"}
	for _, tc := range []struct {
		cutoff                           string
		count                            int
		delay, rate, actual, performance bool
	}{
		{"2024-03-04T10:00:00", 6, false, false, false, false},
		{"2024-03-07T16:59:59", 7, false, true, false, false},
		{"2024-03-07T17:00:00", 7, true, true, false, false},
		{"2024-03-11T15:59:59", 8, true, true, true, false},
		{"2024-03-11T16:00:00", 9, true, true, true, true},
	} {
		q.AsOf = moment(t, tc.cutoff).Time()
		got, err := guanchao.Query(ctx, client, security.IPOEndpoint(), sel, q)
		if err != nil || len(got.Records) != tc.count {
			t.Fatalf("%s 字段数 %d: %v", tc.cutoff, len(got.Records), err)
		}
		var rate, actual, performance, plan bool
		for _, r := range got.Records {
			e := r.Value
			switch e.Field {
			case security.IssuePrice:
				if e.Value.Number.String() != "11.07" {
					t.Fatal("输入或上次查询污染发行价")
				}
				*e.Value.Number = model.DecimalFromInt(100)
			case security.AllotmentRate:
				rate = true
			case security.FirstDayReturn:
				performance = true
			case security.ListingDate:
				if e.Kind == security.IPOActual {
					actual = true
					continue
				}
				plan = true
				if tc.delay && (e.OriginalDay != "2024-03-08" || e.Day != "2024-03-11") || !tc.delay && (e.OriginalDay != "" || e.Day != "2024-03-08") {
					t.Fatalf("日期变更: %+v", e)
				}
			}
		}
		if !plan || rate != tc.rate || actual != tc.actual || performance != tc.performance {
			t.Errorf("%s 计划或实际字段提前/遗漏", tc.cutoff)
		}
	}
	q.Dates = model.DateRange{Start: "2024-03-08", End: "2024-03-08"}
	old, err := c.Lookup(ctx, q)
	if err != nil || !old.Empty() {
		t.Fatalf("旧计划日期不应重新出现: %v", err)
	}
	q.Dates, q.Venue = span.Dates, ""
	all, err := c.Lookup(ctx, q)
	if !errors.Is(err, model.ErrPartial) || len(all.Failures) != 2 || len(all.Records) != 9 {
		t.Fatalf("跨场所缺史: %v", err)
	}
	q.Venue = bj.Venue
	missing, err := c.Lookup(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || missing.Empty() {
		t.Fatalf("北交所缺史: %v", err)
	}
}

func TestIPOInsufficientPrecisionAndConflict(t *testing.T) {
	span, events := schedule(t)
	first := events[0]
	change := first
	change.Revised = &model.Publication{Day: "2024-03-04", Zone: "Asia/Shanghai"}
	conflicting := first
	conflicting.Day = "2024-03-02"
	q := security.IPOQuery{Market: sz.Market, Venue: sz.Venue, Dates: span.Dates, AsOf: moment(t, "2024-03-04T10:00:00").Time()}
	for _, tc := range []struct {
		variant security.IPOEvent
		cause   error
	}{{change, model.ErrTimeUncertain}, {conflicting, security.ErrHistoryConflict}} {
		c, err := security.NewIPOCalendar("issues", []security.IPOCoverage{span}, []security.IPOEvent{first, tc.variant, events[1]})
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Lookup(context.Background(), q)
		if !errors.Is(err, tc.cause) || len(got.Records) != 1 || got.Records[0].Value.Field != security.IssuePE {
			t.Fatalf("独立保留确定字段: %v", err)
		}
	}
	first.Field = security.FirstDayReturn
	if _, err := security.NewIPOCalendar("issues", []security.IPOCoverage{span}, []security.IPOEvent{first}); !errors.Is(err, model.ErrData) {
		t.Fatal("首日涨跌幅不能用币种单位")
	}
}

func TestFutureActualDoesNotOverridePlan(t *testing.T) {
	span, events := schedule(t)
	planned := events[2]
	actual := planned
	actual.Kind = security.IPOActual // 把尚未到来的申购日误写为已执行。
	c, err := security.NewIPOCalendar("issues", []security.IPOCoverage{span}, []security.IPOEvent{planned, actual})
	if err != nil {
		t.Fatal(err)
	}
	q := security.IPOQuery{Market: sz.Market, Venue: sz.Venue, Dates: span.Dates, AsOf: moment(t, "2024-03-03T23:59:59").Time()}
	r, err := c.Lookup(context.Background(), q)
	if !errors.Is(err, security.ErrHistoryConflict) || len(r.Records) != 1 || r.Records[0].Value.Kind != security.IPOPlan {
		t.Fatalf("不应返回未来结果: %v", err)
	}
}

func TestIPOChangesAndCodes(t *testing.T) {
	span, _ := schedule(t)
	collected := moment(t, "2024-03-20T12:34:56")
	first := security.IPOEvent{Scope: sz, ID: "issuer", Offering: "first", Field: security.ListingDate, Kind: security.IPOPlan, Day: "2024-03-08",
		Published: model.Publication{At: moment(t, "2024-03-01T09:00:00")}, IssueCode: "issue-A", Collected: collected}
	later := first
	later.Kind = security.IPOPostponed
	later.Revised = &model.Publication{At: moment(t, "2024-03-07T17:00:00")}
	later.Instrument = &model.InstrumentID{Market: sz.Market, Venue: sz.Venue, Asset: sz.Asset, Code: "000011"}
	later.SubscriptionCode = "online-B"
	moved := later
	moved.Kind = security.IPOPlan
	moved.Day = "2024-03-15"
	moved.Revised = &model.Publication{At: moment(t, "2024-03-11T08:00:00")}
	stopped := moved
	stopped.Kind = security.IPOSuspended
	stopped.Revised = &model.Publication{At: moment(t, "2024-03-12T08:00:00")}
	canceled := stopped
	canceled.Kind = security.IPOCanceled
	canceled.Revised = &model.Publication{At: moment(t, "2024-03-13T08:00:00")}
	other := first
	other.Offering = "second"
	other.Field = security.IssueDate
	other.Day = "2024-03-18"
	duplicate := first
	duplicate.Collected = moment(t, "2024-03-25T12:30:00")
	c, err := security.NewIPOCalendar("filings", []security.IPOCoverage{span}, []security.IPOEvent{duplicate, canceled, later, stopped, first, moved, other})
	if err != nil {
		t.Fatal(err)
	}
	*collected = *moment(t, "2024-03-30T10:00:00")
	later.Instrument.Code = "000012"
	client := guanchao.NewClient()
	if err := c.Register(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "filings", Method: model.MethodCustom}
	q := security.IPOQuery{Market: sz.Market, Venue: sz.Venue, ID: "issuer", Dates: span.Dates}
	for _, tc := range []struct {
		at            string
		kind          security.IPOKind
		day, original model.Date
	}{
		{"2024-03-07T16:59:59", security.IPOPlan, first.Day, ""},
		{"2024-03-07T17:00:00", security.IPOPostponed, first.Day, ""},
		{"2024-03-11T08:00:00", security.IPOPlan, moved.Day, first.Day},
		{"2024-03-12T08:00:00", security.IPOSuspended, moved.Day, first.Day},
		{"2024-03-18T18:00:00", security.IPOCanceled, moved.Day, first.Day},
	} {
		q.AsOf = moment(t, tc.at).Time()
		r, err := guanchao.Query(t.Context(), client, security.IPOEndpoint(), sel, q)
		if err != nil || len(r.Records) != 2 || r.Records[1].Value.Offering != "second" || r.Records[1].Value.Kind != security.IPOPlan {
			t.Fatal(tc, r, err)
		}
		row := r.Records[0]
		v := row.Value
		if v.Day != tc.day || v.Kind != tc.kind || v.OriginalDay != tc.original || v.IssueCode != "issue-A" || row.Meta == nil || row.Meta.Collected.String() != "2024-03-20T12:34:56+08:00" {
			t.Fatal(tc, v)
		}
		if v.Revised == nil {
			if v.Instrument != nil || v.SubscriptionCode != "" {
				t.Fatal("提前泄漏后续代码")
			}
		} else {
			if v.Instrument == nil || v.Instrument.Code != "000011" || v.SubscriptionCode != "online-B" {
				t.Fatal(v)
			}
			v.Instrument.Code = "changed"
		}
	}
	q.Dates = model.DateRange{Start: first.Day, End: first.Day}
	if r, err := c.Lookup(t.Context(), q); err != nil || !r.Empty() {
		t.Fatal("新计划移走后旧日不应重现", r, err)
	}
	later.Instrument.Venue = model.VenueXSHG
	if _, err := security.NewIPOCalendar("filings", []security.IPOCoverage{span}, []security.IPOEvent{later}); !errors.Is(err, model.ErrData) {
		t.Fatal("跨场所股票身份", err)
	}
}

// 申购或上市计划错记为结果后，不能随着查询日推移自动变成已执行。
func TestIPOExecutionEvidence(t *testing.T) {
	span, events := schedule(t)
	q := security.IPOQuery{Market: sz.Market, Venue: sz.Venue, Dates: span.Dates, AsOf: moment(t, "2024-03-12T09:00:00").Time()}
	plan := security.IPOEvent{Scope: sz, ID: "issuer", Offering: "first", Field: security.ListingDate,
		Kind: security.IPOPlan, Day: "2024-03-04", Published: model.Publication{Day: "2024-03-03", Zone: span.Zone}}
	reported := plan
	reported.Kind = security.IPOActual
	paid := reported
	paid.Field = security.Payment
	late := reported
	late.Field = security.FirstDayReturn
	n := model.DecimalFromInt(1)
	late.Value = &model.Value{Number: &n, Unit: model.UnitPercent}
	late.Collected = moment(t, "2024-03-12T08:00:00")
	split := reported
	split.Published.Zone = "UTC" // 3 日 UTC 在上海可能为 3 日或 4 日。
	corrected := reported
	corrected.Revised = &model.Publication{Day: reported.Day, Zone: span.Zone}
	premature := reported
	premature.Day = "2024-03-06"
	premature.Revised = &model.Publication{At: moment(t, "2024-03-05T23:59:59")}
	for _, tc := range []struct {
		name   string
		events []security.IPOEvent
		want   error
	}{
		{"listing", []security.IPOEvent{reported}, security.ErrHistoryConflict},
		{"payment", []security.IPOEvent{paid}, security.ErrHistoryConflict},
		{"first-day-return", []security.IPOEvent{late}, security.ErrHistoryConflict},
		{"ambiguous-date", []security.IPOEvent{split}, model.ErrTimeUncertain},
		{"premature-revision", []security.IPOEvent{premature}, security.ErrHistoryConflict},
		{"same-day-correction", []security.IPOEvent{reported, corrected}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := append([]security.IPOEvent{plan}, tc.events...)
			c, err := security.NewIPOCalendar("issues", []security.IPOCoverage{span}, entries)
			if err != nil {
				t.Fatal(err)
			}
			r, err := c.Lookup(t.Context(), q)
			if tc.want == nil {
				haveRevision := false
				for _, row := range r.Records {
					if row.Value.Kind == security.IPOActual && row.Value.Revised != nil {
						haveRevision = true
					}
				}
				if err != nil || len(r.Records) != 2 || !haveRevision {
					t.Fatalf("事后证实的更正版不可见：%v", err)
				}
			} else if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Kind != security.IPOPlan {
				t.Fatalf("结果证据应报 %v，计划应保留。实际 err=%v rows=%d", tc.want, err, len(r.Records))
			}
		})
	}
	// 发行价和市盈率可以提前公布。
	var prices []security.IPOEvent
	for _, e := range events {
		if e.Field == security.IssuePrice || e.Field == security.IssuePE {
			e.Day = plan.Day
			prices = append(prices, e)
		}
	}
	c, err := security.NewIPOCalendar("terms", []security.IPOCoverage{span}, prices)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := c.Lookup(t.Context(), q); err != nil || len(r.Records) != 2 {
		t.Fatalf("提前定价：%v", err)
	}
}
