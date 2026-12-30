package main

import (
	"context"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// 自编两条跨午休的记录。即使其他分钟全缺，也要逐段按实际参与数核对。
func TestPartialWindows(t *testing.T) {
	req, err := sample("920002.BJ")
	if err != nil {
		t.Fatal(err)
	}
	day := req.Dates.Start
	span := model.DateRange{Start: day, End: day}
	series := stock.BarSeries{ID: req.ID, Period: stock.Minute1, Dates: span}
	for i, stamp := range []string{"11:30:00", "13:01:00"} {
		at, err := model.ParseInstant(string(day) + "T" + stamp + "+08:00")
		if err != nil {
			t.Fatal(err)
		}
		num, one := model.DecimalFromInt(int64(i+1)), model.DecimalFromInt(1)
		price := model.Value{Number: &num, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
		in := stock.DailyInput{ID: req.ID, Date: day, Basis: stock.Unadjusted, Status: stock.Provisional,
			Open: price, High: price, Low: price, Close: price, Amount: price, Volume: model.Value{Number: &one, Unit: model.UnitShare}}
		series.Rows = append(series.Rows, stock.BarInput{DailyInput: in, Label: stock.EndLabel, Period: stock.Minute1, At: &at})
	}
	src, err := stock.NewBarSource("synthetic", series)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err := src.Register(c); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	q := stock.BarRequest{ID: req.ID, Dates: span, AsOf: time.Now(), Calendar: req.Calendar, Period: stock.Minute1}
	raw, err := stock.QueryBars(ctx, c, sel, q)
	if err == nil || onlyGaps(raw, err) != nil || len(raw.Gaps) != 238 {
		t.Fatal("missing inputs", err)
	}
	q.Period = stock.Minute60
	ag, err := stock.Aggregate(ctx, c, sel, q, stock.Minute1)
	if err == nil || onlyGaps(ag, err) != nil || len(ag.Result.Records) != 2 {
		t.Fatal("partial windows", err)
	}
	groups := groupByEnd(raw, 60)
	for _, rec := range ag.Result.Records {
		b := rec.Value
		if !b.Incomplete || !matches(b, groups[b.Window.Times.End.Unix()], 60) {
			t.Fatal("misaligned partial window")
		}
	}
}
