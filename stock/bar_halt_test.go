package stock_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
)

func TestPeriodHaltOnClosure(t *testing.T) {
	// 两个开市日分别落在不同周和不同月。仅前一段有休市日被报作整日停牌。
	span := model.DateRange{Start: "2000-01-01", End: "2000-02-29"}
	const conflict model.Date = "2000-01-29"
	rows := []stock.DailyInput{row("2000-01-28"), row("2000-02-02")}
	var days []calendar.Day
	for d := span.Start; d <= span.End; d, _ = d.AddDays(1) {
		day := calendar.Day{Date: d, Status: calendar.Holiday}
		if d == rows[0].Date || d == rows[1].Date {
			day.Status = calendar.Open
		}
		days = append(days, day)
	}
	id := request().ID
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	stamp := moment(t, span.End, "18:00")
	c := guanchao.NewClient()
	ds, err := stock.NewCollectedDailySource(sel.Source, stamp, stock.DailySeries{ID: id, Dates: span, Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	if err := ds.Register(c); err != nil {
		t.Fatal(err)
	}
	cal := schedule(t, span, days...)
	for _, p := range []stock.Period{stock.Week, stock.Month} {
		t.Run(string(p), func(t *testing.T) {
			q := stock.BarRequest{ID: id, Calendar: cal, AsOf: stamp.Time(), Period: p,
				Dates: model.DateRange{Start: rows[0].Date, End: rows[1].Date}, Halted: map[model.Date]string{conflict: "claim"}}
			series := stock.BarSeries{ID: id, Period: p, Dates: span}
			for _, r := range rows {
				series.Rows = append(series.Rows, stock.BarInput{DailyInput: r, Label: stock.EndLabel, Period: p})
			}
			source, err := stock.NewCollectedBarSource(sel.Source, stamp, series)
			if err != nil {
				t.Fatal(err)
			}
			raw := guanchao.NewClient()
			if err := source.Register(raw); err != nil {
				t.Fatal(err)
			}
			original, originalErr := stock.QueryBars(t.Context(), raw, sel, q)
			merged, mergedErr := stock.Aggregate(t.Context(), c, sel, q, stock.Day)
			check := func(label string, r stock.BarResult, err error) {
				t.Helper()
				var day *calendar.DayError
				if !errors.As(err, &day) || day.Date != conflict || !errors.Is(err, calendar.ErrConflict) ||
					!errors.Is(err, model.ErrPartial) || len(r.Result.Records) != 2 ||
					!r.Result.Records[0].Value.Incomplete || r.Result.Records[0].Value.Status != stock.Provisional || r.Result.Records[1].Value.Incomplete {
					t.Errorf("%s 冲突窗口未隔离 %s %v", label, r.Result.Completeness, err)
				}
			}
			check("原生", original, originalErr)
			check("合成", merged, mergedErr)
			h, err := reconcile.BarPairs(id, p, original, merged, barTerms)
			if !errors.Is(err, reconcile.ErrUnresolved) || !errors.Is(err, calendar.ErrConflict) || h.Skipped != 1 || h.Equal != 6 {
				t.Errorf("仅第二个窗口可以比较 %v %v", h, err)
			}
		})
	}
}

func TestMinuteHaltOnClosure(t *testing.T) {
	q := intraday(t, "11:29", "11:30")
	open, err := q.Calendar.Lookup(sampleDay, q.AsOf)
	if err != nil {
		t.Fatal(err)
	}
	q.Dates.Start = "2000-01-30"
	q.Period = stock.Minute1
	q.Halted = map[model.Date]string{q.Dates.Start: "claim"}
	c, sel := native(t, q, q.Period, minute(t, "11:30", 1200))
	for _, known := range []bool{true, false} {
		days := []calendar.Day{open}
		want := calendar.ErrGap
		if known {
			days = append(days, calendar.Day{Date: q.Dates.Start, Status: calendar.Weekend})
			want = calendar.ErrConflict
		}
		q.Calendar = schedule(t, q.Dates, days...)
		r, e := stock.QueryBars(t.Context(), c, sel, q)
		if !errors.Is(e, want) || errors.Is(e, calendar.ErrConflict) != known || len(r.Result.Records) != 1 || r.Result.Records[0].Value.Incomplete || len(r.Gaps) > 0 {
			t.Errorf("休市已证=%v 不能丢失开市分钟或推测未报日 %s %v", known, r.Result.Completeness, e)
		}
	}
}
