package main

import (
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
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
	ctx := t.Context()
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	// 直接注册的合成源不经过 ashareminute.Open。按文件的两个分桶测试，
	// 不能把实际交易所的开盘集合竞价也算入应有的 240 根。
	info := req.Calendar.Info()
	info.Source, info.Method, info.Origin, info.Dates = sel.Source, sel.Method, model.OriginRaw, span
	start, err := time.Parse(time.RFC3339, string(day)+"T09:30:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	afternoon := start.Add(3*time.Hour + 30*time.Minute)
	cal, err := calendar.New(info, []calendar.Day{{
		Date: day, Status: calendar.Open, Published: model.Publication{Day: day, Zone: info.Zone},
		Sessions: []calendar.Session{
			{Kind: "bars", Period: model.TimeRange{Start: start, End: start.Add(2 * time.Hour)}},
			{Kind: "bars", Period: model.TimeRange{Start: afternoon, End: afternoon.Add(2 * time.Hour)}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	q := stock.BarRequest{ID: req.ID, Dates: span, AsOf: time.Now(), Calendar: cal, Period: stock.Minute1}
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

func TestAmountOutside(t *testing.T) {
	value := func(n int64) model.Value {
		v := model.DecimalFromInt(n)
		return model.Value{Number: &v}
	}
	row := stock.DailyInput{Low: value(9), High: value(11), Volume: value(100)}
	for _, amount := range []int64{899, 900, 1100, 1101} {
		row.Amount = value(amount)
		if amountOutside(row) != (amount == 899 || amount == 1101) {
			t.Fatalf("金额边界 %d", amount)
		}
	}
}
