package stock_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/stock/reconcile"
)

var barTerms = reconcile.Terms{Prices: reconcile.SameScope, Trading: reconcile.SameScope, Reference: "synthetic-sessions"}

func TestCollectedBarSource(t *testing.T) {
	q := intraday(t, "11:29", "11:30")
	row := minute(t, "11:30", 1200)
	series := stock.BarSeries{ID: q.ID, Period: stock.Minute1, Dates: q.Dates, Rows: []stock.BarInput{row}}
	if _, err := stock.NewCollectedBarSource("intraday", model.Instant{}, series); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	for _, stamp := range []string{"", "11:29", "11:30"} {
		sel := guanchao.Selection{Source: "intraday", Method: model.MethodCustom}
		c := guanchao.NewClient(guanchao.WithEnvironment(env))
		var src *stock.BarSource
		var err error
		if stamp == "" {
			src, err = stock.NewBarSource(sel.Source, series)
		} else {
			src, err = stock.NewCollectedBarSource(sel.Source, moment(t, sampleDay, stamp), series)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = src.RegisterFor(c, env); err != nil {
			t.Fatal(err)
		}
		native := q
		native.Period = stock.Minute1
		raw, err := stock.QueryBars(t.Context(), c, sel, native)
		if err != nil || (raw.Input.Collected == nil) != (stamp == "") {
			t.Fatal(stamp, raw.Input, err)
		}
		if stamp != "" {
			*raw.Input.Collected = model.Instant{} // 不能影响后续查询。
		}
		bars, err := stock.Aggregate(t.Context(), c, sel, q, stock.Minute1)
		if err != nil || bars.Result.Meta.Collected != nil || stamp != "" && (bars.Input.Collected == nil || *bars.Input.Collected != moment(t, sampleDay, stamp)) {
			t.Fatal(stamp, bars, err)
		}
		h, err := reconcile.BarPairs(q.ID, q.Period, bars, bars, barTerms)
		if stamp == "11:30" {
			if err != nil || h.Equal != 6 || !h.SameSource || h.Independent {
				t.Fatal(h, err)
			}
		} else if !errors.Is(err, reconcile.ErrUnresolved) || h.Skipped != 1 || !errors.Is(h.Pairs[0].Issue, model.ErrTimeUncertain) {
			t.Fatal(stamp, h, err)
		}
	}
}

// 一行独立的取得时间应优先于整批时间。
type timedBar struct {
	*stock.BarSource
	collected *model.Instant
}

func (p timedBar) FetchPage(ctx context.Context, q stock.BarRequest, cursor string) (guanchao.Page[stock.BarInput], error) {
	page, err := p.BarSource.FetchPage(ctx, q, cursor)
	if p.collected != nil && len(page.Result.Records) == 1 {
		m := page.Result.Meta
		m.Collected = p.collected
		page.Result.Records[0].Meta = &m
	}
	return page, err
}

func TestNativePeriodCollection(t *testing.T) {
	// 自编日历仅 7、8、9 日开市，9 日该股整日停牌。周、月最后应报日都是 8 日。
	span := model.DateRange{Start: "2000-02-01", End: "2000-02-29"}
	dates := model.DateRange{Start: "2000-02-07", End: "2000-02-09"}
	var days []calendar.Day
	for d := span.Start; d <= span.End; d, _ = d.AddDays(1) {
		status := calendar.Holiday
		if dates.Contains(d) {
			status = calendar.Open
		}
		days = append(days, calendar.Day{Date: d, Status: status})
	}
	q := stock.BarRequest{ID: request().ID, Dates: dates, Calendar: schedule(t, span, days...), AsOf: moment(t, "2000-03-01", "10:00").Time(), Halted: map[model.Date]string{dates.End: "halt"}}
	early, valid := moment(t, dates.Start, "23:59"), moment(t, "2000-02-08", "16:00")
	for _, period := range []stock.Period{stock.Week, stock.Month} {
		q.Period = period
		v := stock.BarInput{DailyInput: row(dates.Start), Label: stock.StartLabel, Period: period}
		sel := guanchao.Selection{Source: "observed", Method: model.MethodCustom}
		read := func(query stock.BarRequest, batch model.Instant, override *model.Instant) (stock.BarResult, error) {
			src, err := stock.NewCollectedBarSource(sel.Source, batch, stock.BarSeries{ID: q.ID, Period: period, Dates: dates, Rows: []stock.BarInput{v}})
			if err != nil {
				t.Fatal(err)
			}
			c := guanchao.NewClient()
			scope := guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: string(period), Dates: &dates}
			if err := guanchao.Register(c, stock.BarEndpoint(), sel.Source, sel.Method, []guanchao.Scope{scope}, timedBar{src, override}); err != nil {
				t.Fatal(err)
			}
			return stock.QueryBars(t.Context(), c, sel, query)
		}
		good, err := read(q, early, &valid)
		if err != nil || len(good.Result.Records) != 1 || good.Result.Records[0].Value.Incomplete {
			t.Fatal(period, good, err)
		}
		if h, err := reconcile.BarPairs(q.ID, period, good, good, barTerms); err != nil || h.Equal != 6 {
			t.Fatal("行级时间充分", period, h, err)
		}
		for _, override := range []*model.Instant{nil, &early} {
			batch := early
			if override != nil {
				batch = valid
			}
			bad, err := read(q, batch, override)
			if !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrPartial) || len(bad.Result.Records) != 1 {
				t.Error(period, "取得过早", bad.Result.Completeness, err)
			} else if b := bad.Result.Records[0].Value; !b.Incomplete || b.Status != stock.Provisional || b.Inputs[0].Value.Status != stock.Final {
				t.Error("完整性和原报", b)
			}
			h, err := reconcile.BarPairs(q.ID, period, good, bad, barTerms)
			if !errors.Is(err, reconcile.ErrUnresolved) || !errors.Is(err, model.ErrTimeUncertain) || h.Equal != 0 || h.Skipped != 1 {
				t.Error(period, "对账", h.Equal, h.Skipped, err)
			}
		}
		running := q
		running.AsOf, running.Dates.End, running.Halted = early.Time(), dates.Start, nil
		v.Status = stock.Provisional
		active, err := read(running, early, nil)
		if err != nil || len(active.Result.Records) != 1 || !active.Result.Records[0].Value.InProgress || active.Result.Records[0].Value.Incomplete {
			t.Fatal(period, active, err)
		}
	}
}
