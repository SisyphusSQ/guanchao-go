package security_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func moment(t *testing.T, text string) *model.Instant {
	t.Helper()
	v, err := model.ParseInstant(text + "+08:00")
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

// 仅使用合成的日历。3 月 1 日有上午场次，2、3 日休市，7 日摘牌，8 日缺日历。
func halts(t *testing.T, events ...security.Period[security.Halt]) *security.Halts {
	t.Helper()
	pub := model.Publication{Day: "2024-02-20", Zone: "Asia/Shanghai"}
	days := []calendar.Day{
		{Date: "2024-02-29", Status: calendar.Open, Published: pub},
		{Date: "2024-03-01", Status: calendar.Open, Published: pub, Sessions: []calendar.Session{{
			Kind: calendar.Continuous, Period: model.TimeRange{Start: moment(t, "2024-03-01T09:00:00").Time(), End: moment(t, "2024-03-01T11:30:00").Time()},
		}}},
		{Date: "2024-03-02", Status: calendar.Weekend, Published: pub},
		{Date: "2024-03-03", Status: calendar.Holiday, Published: pub},
		{Date: "2024-03-04", Status: calendar.Open, Published: pub},
		{Date: "2024-03-05", Status: calendar.Open, Published: pub},
		{Date: "2024-03-06", Status: calendar.Open, Published: pub},
		{Date: "2024-03-07", Status: calendar.Open, Published: pub},
	}
	cal, err := calendar.New(calendar.Info{Market: sz.Market, Venue: sz.Venue, Zone: pub.Zone, Source: "days", Method: model.MethodCustom, Origin: model.OriginRaw,
		Dates: model.DateRange{Start: "2024-02-29", End: "2024-03-08"}}, days)
	if err != nil {
		t.Fatal(err)
	}
	hist := history(t, security.Timeline{Scope: sz, ID: "A",
		Listings: []security.Period[security.Listing]{
			period("live", security.Listed, "2024-02-29", "2024-03-06"),
			period("removed", security.Delisted, "2024-03-07", "2024-03-07"),
		}, Risks: []security.Period[security.Risk]{period("st", security.OtherWarning, "2024-02-29", "2024-03-06")},
	})
	h, err := security.NewHalts("events", cal, hist, []security.HaltTimeline{{Scope: sz, ID: "A", Periods: events}})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHaltExtensionAndActualResume(t *testing.T) {
	initial := period("one", security.Halt{Status: security.Halted, Reason: "事项核实", Expected: &security.Resumption{Day: "2024-03-04"}}, "2024-03-01", "2024-03-03")
	initial.Published = model.Publication{At: moment(t, "2024-03-01T08:30:00")}
	delay := initial
	delay.Revised = &model.Publication{At: moment(t, "2024-03-04T08:00:00")}
	delay.Dates.End = "2024-03-05"
	delay.Value.Expected = &security.Resumption{Day: "2024-03-06"}
	actual := delay
	actual.Revised = &model.Publication{At: moment(t, "2024-03-06T10:00:00")}
	actual.Value.Actual = &security.Resumption{Day: "2024-03-06"}
	h := halts(t, actual, initial, delay)
	initial.Value.Expected.Day = "2024-03-07"
	ctx := context.Background()
	q := security.HaltQuery{Scope: sz, ID: "A", Dates: model.DateRange{Start: "2024-03-04", End: "2024-03-04"}}
	q.AsOf = moment(t, "2024-03-04T07:59:59").Time()
	old, err := h.Lookup(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || len(old.Records) != 1 || old.Records[0].Value.Status != security.TradingUnknown {
		t.Fatalf("旧预告不能代替实际复牌: %v", err)
	}
	v := old.Records[0].Value.Events[0].Value
	if v.Expected.Day != "2024-03-04" || v.Actual != nil {
		t.Fatal("旧视角泄露未来版本")
	}
	q.AsOf = moment(t, "2024-03-04T08:00:00").Time()
	revised, err := h.Lookup(ctx, q)
	if err != nil || revised.Records[0].Value.Status != security.Halted || revised.Records[0].Value.Events[0].Value.Expected.Day != "2024-03-06" {
		t.Fatalf("延长公告: %v", err)
	}
	q.Dates = model.DateRange{Start: "2024-03-01", End: "2024-03-08"}
	q.AsOf = moment(t, "2024-03-08T18:00:00").Time()
	client := guanchao.NewClient()
	if err := h.Register(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "events", Method: model.MethodCustom}
	got, err := guanchao.Query(ctx, client, security.HaltEndpoint(), sel, q)
	want := []security.TradingStatus{security.Halted, security.MarketClosed, security.MarketClosed, security.Halted, security.Halted, security.Resumed, security.ListingInactive, security.TradingUnknown}
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, calendar.ErrGap) || len(got.Records) != len(want) || got.Failures[0].Object != "calendar" {
		t.Fatalf("缺失日历须保留单日缺口: %v", err)
	}
	for i, record := range got.Records {
		if record.Value.Status != want[i] {
			t.Errorf("日期 %d 状态 %s", i+1, record.Value.Status)
		}
	}
	if got.Records[5].Value.Events[0].Value.Reason != "事项核实" {
		t.Fatal("复牌须能追溯原停牌事由")
	}
}

func TestIntradayHalt(t *testing.T) {
	start := moment(t, "2024-03-01T09:55:17")
	end := moment(t, "2024-03-01T10:05:17")
	ev := period("p", security.Halt{Status: security.Halted, Reason: "盘中暂停", Interval: &model.TimeRange{Start: start.Time(), End: end.Time()},
		Actual: &security.Resumption{Day: "2024-03-01", At: end}}, "2024-03-01", "2024-03-01")
	ev.Published = model.Publication{Day: "2024-03-01", Zone: "Asia/Shanghai"}
	h := halts(t, ev)
	q := security.HaltQuery{Scope: sz, ID: "A", Dates: ev.Dates, AsOf: moment(t, "2024-03-02T01:00:00").Time()}
	for _, tc := range []struct {
		at     time.Time
		status security.TradingStatus
		want   error
	}{
		{time.Time{}, security.IntradayHalt, nil},
		{start.Time().Add(-time.Second), security.TradingUnknown, model.ErrNotCovered},
		{start.Time(), security.Halted, nil},
		{end.Time().Add(-time.Nanosecond), security.Halted, nil},
		{end.Time(), security.Resumed, nil},
		{moment(t, "2024-03-01T12:00:00").Time(), security.OutsideSession, nil},
	} {
		q.At = tc.at
		got, err := h.Lookup(context.Background(), q)
		if !errors.Is(err, tc.want) || len(got.Records) != 1 || got.Records[0].Value.Status != tc.status {
			t.Fatalf("盘中 %s: %v", tc.at, err)
		}
	}
	ev.Value.Interval.Start = start.Time().Add(-24 * time.Hour)
	bad := halts(t, ev)
	q.At = time.Time{}
	if r, err := bad.Lookup(context.Background(), q); !errors.Is(err, security.ErrHistoryConflict) || r.Records[0].Value.Status != security.TradingUnknown {
		t.Fatalf("区间与场次冲突: %v", err)
	}
}

func TestMissingQuoteNeverCreatesHalt(t *testing.T) {
	h := halts(t, period("active", security.Halt{Status: security.NoHalt}, "2024-02-29", "2024-02-29"))
	q := security.HaltQuery{Scope: sz, ID: "A", Dates: model.DateRange{Start: "2024-02-29", End: "2024-03-01"}, AsOf: cutoff}
	for _, report := range []security.QuoteStatus{security.QuoteReported, security.QuoteMissing} {
		q.Reports = map[model.Date]security.QuoteStatus{"2024-02-29": report, "2024-03-01": report}
		r, err := h.Lookup(context.Background(), q)
		if !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || r.Failures[0].Object != "halt" {
			t.Fatalf("缺少停复牌资料: %v", err)
		}
		if r.Records[0].Value.Status != security.NoHalt || r.Records[1].Value.Status != security.TradingUnknown || r.Records[1].Value.Quote != report {
			t.Fatal("行情上报不应改变交易状态")
		}
	}
	q.ID = "unknown"
	if r, err := h.Lookup(context.Background(), q); !errors.Is(err, model.ErrNotCovered) || r.Failures[0].Object != "listing" {
		t.Fatalf("缺少上市依据优先于停复牌判断: %v", err)
	}
}

func TestHaltEvidenceCannotConfirmFutureResume(t *testing.T) {
	ev := period("reported", security.Halt{Status: security.Halted, Reason: "事项核实", Actual: &security.Resumption{Day: "2024-03-06"}}, "2024-03-04", "2024-03-05")
	h := halts(t, ev)
	q := security.HaltQuery{Scope: sz, ID: "A", Dates: model.DateRange{Start: "2024-03-06", End: "2024-03-06"}, AsOf: moment(t, "2024-03-05T15:00:00").Time()}
	r, err := h.Lookup(context.Background(), q)
	if !errors.Is(err, security.ErrHistoryConflict) || r.Records[0].Value.Status != security.TradingUnknown || len(r.Records[0].Value.Events) != 0 {
		t.Fatalf("不能提前确认复牌: %v", err)
	}
	q.At = moment(t, "2024-03-06T09:30:00").Time()
	q.AsOf = moment(t, "2024-03-07T10:00:00").Time()
	r, err = h.Lookup(context.Background(), q)
	if !errors.Is(err, calendar.ErrSessions) || r.Failures[0].Object != "session" {
		t.Fatalf("缺场次不能作点查: %v", err)
	}
}

func TestHaltResumptionEvidenceDate(t *testing.T) {
	plan := period("pause", security.Halt{
		Status: security.Halted, Reason: "核实", Expected: &security.Resumption{Day: "2024-03-06"},
	}, "2024-03-04", "2024-03-05")
	q := security.HaltQuery{Scope: sz, ID: "A", Dates: model.DateRange{Start: "2024-03-06", End: "2024-03-06"}, AsOf: moment(t, "2024-03-07T10:00:00").Time()}
	for _, tc := range []struct {
		name      string
		confirmed model.Publication
		want      error
	}{
		{"前一日误填实际", model.Publication{At: moment(t, "2024-03-05T23:59:59")}, security.ErrHistoryConflict},
		{"跨上海日期", model.Publication{Day: "2024-03-05", Zone: "UTC"}, model.ErrTimeUncertain},
		{"同日确认", model.Publication{Day: "2024-03-06", Zone: "Asia/Shanghai"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			version := plan
			version.Value.Actual = &security.Resumption{Day: "2024-03-06"}
			version.Revised = &tc.confirmed
			got, err := halts(t, plan, version).Lookup(context.Background(), q)
			if !errors.Is(err, tc.want) || len(got.Records) != 1 {
				t.Fatalf("按当版确认时间判断复牌，得到 %v", err)
			}
			row := got.Records[0].Value
			if tc.want == nil {
				if row.Status != security.Resumed || len(row.Events) != 1 || row.Events[0].Revised == nil {
					t.Fatalf("丢失实际复牌版本: %+v", row)
				}
			} else if !errors.Is(err, model.ErrPartial) || row.Status != security.TradingUnknown || len(row.Events) != 0 {
				t.Fatalf("不得按旧预告或冲突版本输出实际复牌: %+v", row)
			}
		})
	}
}

func TestHaltResumeInstantOnWrongStockDay(t *testing.T) {
	event := period("pause", security.Halt{Status: security.Halted, Reason: "核实",
		Actual: &security.Resumption{Day: "2024-03-01", At: moment(t, "2024-02-29T09:30:00")},
	}, "2024-02-29", "2024-02-29")
	// 即使只查停牌日，也不能把复牌日和时刻互相矛盾的事件传给调用方。
	q := security.HaltQuery{Scope: sz, ID: "A", Dates: event.Dates, AsOf: moment(t, "2024-03-02T10:00:00").Time()}
	got, err := halts(t, event).Lookup(context.Background(), q)
	if !errors.Is(err, security.ErrHistoryConflict) || len(got.Records) != 1 || got.Records[0].Value.Status != security.TradingUnknown || len(got.Records[0].Value.Events) != 0 {
		t.Fatalf("沪深北股票复牌时刻必须属于所报复牌日: %v", err)
	}
}

func TestActualResumeDuringAnotherHalt(t *testing.T) {
	day := model.Date("2024-03-01")
	start := moment(t, "2024-03-01T09:57:00")
	end := moment(t, "2024-03-01T10:07:00")
	second := period("intraday", security.Halt{Status: security.Halted, Reason: "另一次临停", Interval: &model.TimeRange{Start: start.Time(), End: end.Time()}}, day, day)
	for _, tc := range []struct {
		resume string
		want   security.TradingStatus
		issue  error
	}{
		{"2024-03-01T09:30:00", security.IntradayHalt, nil},
		{"2024-03-01T10:00:00", security.TradingUnknown, security.ErrHistoryConflict},
	} {
		first := period("first", security.Halt{Status: security.Halted, Reason: "前日停牌", Actual: &security.Resumption{Day: day, At: moment(t, tc.resume)}}, "2024-02-29", "2024-02-29")
		q := security.HaltQuery{Scope: sz, ID: "A", Dates: second.Dates, AsOf: moment(t, "2024-03-02T10:00:00").Time()}
		r, err := halts(t, first, second).Lookup(t.Context(), q)
		if !errors.Is(err, tc.issue) || len(r.Records) != 1 || r.Records[0].Value.Status != tc.want || len(r.Records[0].Value.Events) != 2 {
			t.Fatalf("日摘要忽略实际恢复与另一次停牌的关系 %s %v %v", tc.resume, r, err)
		}
	}
}
