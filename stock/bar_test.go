package stock_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const sampleDay model.Date = "2000-01-31"

func moment(t *testing.T, d model.Date, clock string) model.Instant {
	t.Helper()
	at, err := model.ParseInstant(string(d) + "T" + clock + ":00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func schedule(t *testing.T, dates model.DateRange, days ...calendar.Day) *calendar.Calendar {
	t.Helper()
	id := request().ID
	info := calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "fixture-cal", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: dates}
	for i := range days {
		days[i].Published = model.Publication{Day: "1999-12-01", Zone: info.Zone}
	}
	cal, err := calendar.New(info, days)
	if err != nil {
		t.Fatal(err)
	}
	return cal
}

func intraday(t *testing.T, intervs ...string) stock.BarRequest {
	t.Helper()
	d := calendar.Day{Date: sampleDay, Status: calendar.Open}
	for i := 0; i < len(intervs); i += 2 {
		start, end := moment(t, sampleDay, intervs[i]), moment(t, sampleDay, intervs[i+1])
		d.Sessions = append(d.Sessions, calendar.Session{Kind: calendar.Continuous, Period: model.TimeRange{Start: start.Time(), End: end.Time()}})
	}
	dates := model.DateRange{Start: sampleDay, End: sampleDay}
	return stock.BarRequest{ID: request().ID, Dates: dates, Calendar: schedule(t, dates, d), AsOf: moment(t, sampleDay, "16:00").Time(), Period: stock.Minute5}
}

func minute(t *testing.T, hhmm string, price int64) stock.BarInput {
	t.Helper()
	at := moment(t, sampleDay, hhmm)
	v := row(sampleDay)
	v.Open = num(price, model.UnitCent, model.CurrencyCNY)
	v.Close = num(price+1, model.UnitCent, model.CurrencyCNY)
	v.High = num(price+2, model.UnitCent, model.CurrencyCNY)
	v.Low = num(price-1, model.UnitCent, model.CurrencyCNY)
	v.Turnover = nil
	return stock.BarInput{DailyInput: v, At: &at, Period: stock.Minute1, Label: stock.EndLabel}
}

func native(t *testing.T, q stock.BarRequest, p stock.Period, rows ...stock.BarInput) (*guanchao.Client, guanchao.Selection) {
	t.Helper()
	c := guanchao.NewClient()
	sel := guanchao.Selection{Source: "fixture-k", Method: model.MethodCustom}
	s, err := stock.NewBarSource(sel.Source, stock.BarSeries{ID: q.ID, Period: p, Dates: q.Dates, Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Register(c); err != nil {
		t.Fatal(err)
	}
	if span, ok := s.Depth(q.ID, p); !ok || span != q.Dates {
		t.Fatal("错误的历史范围")
	}
	return c, sel
}

func prices(v stock.Bar) [6]string {
	return [6]string{v.Open.Normalized.Number.String(), v.High.Normalized.Number.String(), v.Low.Normalized.Number.String(),
		v.Close.Normalized.Number.String(), v.Volume.Normalized.Number.String(), v.Amount.Normalized.Number.String()}
}

func TestSessionAnchorsAndCutoff(t *testing.T) {
	ctx := context.Background()
	// 合成场次临时缩短，下午推迟至 13:07，不能沿用上午尾段或整点。
	q := intraday(t, "11:27", "11:30", "13:07", "13:12")
	rows := []stock.BarInput{
		minute(t, "13:09", 1208), minute(t, "11:30", 1202), minute(t, "13:12", 1205),
		minute(t, "11:28", 1200), minute(t, "13:11", 1203), minute(t, "11:29", 1199),
		minute(t, "13:08", 1204), minute(t, "13:10", 1206),
	}
	c, sel := native(t, q, stock.Minute1, rows...)
	agg, err := stock.Aggregate(ctx, c, sel, q, stock.Minute1)
	if err != nil || len(agg.Result.Records) != 2 || agg.Result.Meta.Origin != model.OriginDerived ||
		agg.Input.Method != model.MethodCustom || agg.Result.Meta.Method != model.MethodCompute {
		t.Fatalf("聚合结果: %v", err)
	}
	a, b := agg.Result.Records[0].Value, agg.Result.Records[1].Value
	if a.Count != 3 || !a.Window.Short || a.Status != stock.Final || !a.Window.Times.End.Equal(moment(t, sampleDay, "11:30").Time()) ||
		b.Count != 5 || b.Window.Short || !b.Window.Times.Start.Equal(moment(t, sampleDay, "13:07").Time()) ||
		prices(a) != [6]string{"12.00", "12.04", "11.98", "12.03", "2400", "30000"} ||
		prices(b) != [6]string{"12.04", "12.10", "12.02", "12.06", "4000", "50000"} {
		t.Fatalf("午休前后手算不一致: %v %v", prices(a), prices(b))
	}
	if a.Inputs[0].Value.Volume.Unit != model.UnitLot || a.Inputs[0].Value.Lot.Multiplier.String() != "200" {
		t.Fatal("丢失原手数和依据")
	}
	if _, err = stock.QueryBars(ctx, c, sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("原生查询自动改用合成")
	}
	for _, from := range []stock.Period{stock.Minute5, stock.Minute15, stock.Day, stock.Week} {
		if _, err = stock.Aggregate(ctx, c, sel, q, from); !errors.Is(err, model.ErrUnsupported) {
			t.Fatalf("错误拆分 %s: %v", from, err)
		}
	}

	// 已收两个完整分钟，第三分钟尚未收到。此前无缺口，不能提前认定收盘。
	q = intraday(t, "13:07", "13:12")
	q.AsOf = moment(t, sampleDay, "13:09").Time().Add(10 * time.Second)
	c, sel = native(t, q, stock.Minute1, rows[0], rows[6])
	agg, err = stock.Aggregate(ctx, c, sel, q, stock.Minute1)
	if err != nil || len(agg.Pending) != 1 || len(agg.Gaps) != 0 || len(agg.Result.Records) != 1 ||
		agg.Result.Records[0].Value.Status != stock.Provisional || !agg.Result.Records[0].Value.InProgress ||
		agg.Result.Records[0].Value.Incomplete || agg.Result.Records[0].Value.Count != 2 {
		t.Fatalf("进行中与缺口混淆: %v", err)
	}
}

func TestNativeAndResampledMinutes(t *testing.T) {
	ctx := context.Background()
	q := intraday(t, "09:30", "10:30")
	var fine []stock.BarInput
	for i := range 60 {
		fine = append(fine, minute(t, fmt.Sprintf("%02d:%02d", 9+(i+31)/60, (i+31)%60), 1200))
	}
	base, sel := native(t, q, stock.Minute1, fine...)
	for _, tc := range []struct {
		p stock.Period
		n int
	}{{stock.Minute1, 1}, {stock.Minute5, 5}, {stock.Minute15, 15}, {stock.Minute30, 30}, {stock.Minute60, 60}} {
		t.Run(string(tc.p), func(t *testing.T) {
			q.Period = tc.p
			var rows []stock.BarInput
			for i := 0; i < 60; i += tc.n {
				v := minute(t, fmt.Sprintf("%02d:%02d", 9+(i+30)/60, (i+30)%60), 1200)
				v.Period, v.Label = tc.p, stock.StartLabel
				v.Volume = num(4*int64(tc.n), model.UnitLot, "")
				v.Amount = num(int64(tc.n), model.UnitTenThousand, model.CurrencyCNY)
				rows = append(rows, v)
			}
			c, s := native(t, q, tc.p, rows...)
			direct, err := stock.QueryBars(ctx, c, s, q)
			if err != nil || len(direct.Result.Records) != 60/tc.n || direct.Result.Meta.Origin != model.OriginRaw {
				t.Fatalf("原生: %v", err)
			}
			if tc.n == 1 {
				return
			}
			derived, err := stock.Aggregate(ctx, base, sel, q, stock.Minute1)
			if err != nil || len(derived.Result.Records) != len(direct.Result.Records) {
				t.Fatalf("重采样: %v", err)
			}
			for i, r := range derived.Result.Records {
				d := direct.Result.Records[i].Value
				if prices(d) != prices(r.Value) || d.Count != 1 || r.Value.Count != tc.n || d.Label != stock.StartLabel ||
					r.Value.Label != stock.EndLabel || !d.At.Time().Equal(r.Value.Window.Times.Start) || !r.Value.At.Time().Equal(d.Window.Times.End) {
					t.Fatalf("第 %d 个区间不一致", i)
				}
			}
		})
	}
}

func TestBarDefects(t *testing.T) {
	q := intraday(t, "11:25", "11:30")
	rows := []stock.BarInput{minute(t, "11:26", 1200), minute(t, "11:27", 1203), minute(t, "11:29", 1202), minute(t, "11:30", 1204)}
	rows[1].Basis = stock.Adjusted
	rows = append(rows, rows[0], minute(t, "11:29", 1210), minute(t, "12:20", 1000))
	c, sel := native(t, q, stock.Minute1, rows...)
	out, err := stock.Aggregate(context.Background(), c, sel, q, stock.Minute1)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, stock.ErrPriceBasis) || !errors.Is(err, stock.ErrBarGap) ||
		!errors.Is(err, stock.ErrBarConflict) || !errors.Is(err, stock.ErrBarAlignment) ||
		len(out.Result.Records) != 1 || len(out.Duplicates) != 1 || len(out.Conflicts) != 1 || len(out.Conflicts[0].Records) != 2 || len(out.Gaps) != 3 {
		t.Fatalf("缺少错误定位: %v", err)
	}
	bar := out.Result.Records[0].Value
	if bar.Count != 2 || !bar.Incomplete || bar.Status != stock.Provisional || bar.Volume.Normalized.Number.String() != "1600" ||
		!out.Gaps[1].Window.Times.End.Equal(moment(t, sampleDay, "11:28").Time()) {
		t.Fatal("缺档或坏行被补算")
	}
	q = intraday(t, "11:25", "11:30")
	c, sel = native(t, q, stock.Minute1, rows[0], rows[3])
	q.Halted = map[model.Date]string{sampleDay: "halt-notice"}
	out, err = stock.Aggregate(context.Background(), c, sel, q, stock.Minute1)
	if !errors.Is(err, stock.ErrBarAlignment) || len(out.Result.Records) != 0 || len(out.Gaps) != 0 {
		t.Fatal("停牌日生成了行情")
	}
}

func TestWeeklyMonthlyAndLongClosure(t *testing.T) {
	ctx := context.Background()
	span := model.DateRange{Start: "2000-01-01", End: "2000-03-05"}
	dates := []model.Date{"2000-01-28", "2000-01-31", "2000-02-01", "2000-02-14", "2000-02-29"}
	var days []calendar.Day
	for day := span.Start; day <= span.End; day, _ = day.AddDays(1) {
		status := calendar.Holiday
		if slices.Contains(dates, day) {
			status = calendar.Open
		}
		days = append(days, calendar.Day{Date: day, Status: status})
	}
	q := stock.BarRequest{ID: request().ID, Dates: model.DateRange{Start: dates[0], End: dates[4]},
		Calendar: schedule(t, span, days...), AsOf: moment(t, "2000-03-06", "10:00").Time()}
	var daily []stock.DailyInput
	for _, d := range dates {
		daily = append(daily, row(d))
	}
	src, err := stock.NewDailySource("fine-calendar", stock.DailySeries{ID: q.ID, Dates: q.Dates, Rows: daily})
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err = src.Register(c); err != nil {
		t.Fatal(err)
	}
	fine := guanchao.Selection{Source: "fine-calendar", Method: model.MethodCustom}
	for _, tc := range []struct {
		period stock.Period
		last   []model.Date
		counts []int
	}{
		{stock.Week, []model.Date{dates[0], dates[2], dates[3], dates[4]}, []int{1, 2, 1, 1}},
		{stock.Month, []model.Date{dates[1], dates[4]}, []int{2, 3}},
	} {
		q.Period = tc.period
		var nativeRows []stock.BarInput
		for i, d := range tc.last {
			v := row(d)
			n := int64(tc.counts[i])
			v.Volume = num(n*800, model.UnitShare, "")
			v.Amount = num(n*10000, model.UnitCurrency, model.CurrencyCNY)
			v.Lot, v.Turnover = nil, nil
			nativeRows = append(nativeRows, stock.BarInput{DailyInput: v, Label: stock.EndLabel, Period: tc.period})
		}
		source, sel := native(t, q, tc.period, nativeRows...)
		raw, err := stock.QueryBars(ctx, source, sel, q)
		if err != nil || len(raw.Result.Records) != len(tc.counts) {
			t.Fatalf("%s 原生: %v", tc.period, err)
		}
		result, err := stock.Aggregate(ctx, c, fine, q, stock.Day)
		if err != nil || len(result.Result.Records) != len(tc.counts) {
			t.Fatalf("%s 重采样: %v", tc.period, err)
		}
		for i, r := range result.Result.Records {
			if r.Value.Count != tc.counts[i] || r.Value.Date != tc.last[i] ||
				prices(r.Value) != prices(raw.Result.Records[i].Value) || r.Value.Status != stock.Final {
				t.Fatalf("%s #%d 聚合位置或量额错误", tc.period, i)
			}
		}
	}
	t.Run("month_start_on_holiday", func(t *testing.T) {
		// 自编的月键为 1 日，但本月首个交易日为 28 日。原生量额刻意与两个日值之和不同。
		month := q
		month.Period = stock.Month
		month.Dates = model.DateRange{Start: span.Start, End: dates[1]}
		v := stock.BarInput{DailyInput: row(span.Start), Period: stock.Month, Label: stock.StartLabel}
		v.Volume = num(16, model.UnitLot, "")
		v.Amount = num(4, model.UnitTenThousand, model.CurrencyCNY)
		v.Turnover = nil
		cl, sel := native(t, month, stock.Month, v)
		if _, e := stock.QueryBars(ctx, cl, sel, month); !errors.Is(e, stock.ErrBarAlignment) {
			t.Fatalf("休市月初不能用作交易日标签，得到 %v", e)
		}
		// 适配器按来源定义映射标签，不能按四价一致推测量额也一致。
		v.Date = dates[0]
		month.Dates.Start = dates[0]
		cl, sel = native(t, month, stock.Month, v)
		direct, err := stock.QueryBars(ctx, cl, sel, month)
		if err != nil || len(direct.Result.Records) != 1 {
			t.Fatal("首个交易日标签", err)
		}
		merged, err := stock.Aggregate(ctx, c, fine, month, stock.Day)
		if err != nil || len(merged.Result.Records) != 1 {
			t.Fatal("两日合成月线", err)
		}
		a, b := direct.Result.Records[0].Value, merged.Result.Records[0].Value
		if a.Window.Dates != b.Window.Dates || a.Date != dates[0] || b.Date != dates[1] ||
			a.Count != 1 || b.Count != 2 || direct.Result.Meta.Origin != model.OriginRaw || merged.Result.Meta.Origin != model.OriginDerived {
			t.Fatal("应按同一自然月核对，保留各自标签、出处及条数")
		}
		x, y := prices(a), prices(b)
		if !slices.Equal(x[:4], y[:4]) || x[4] != "3200" || x[5] != "40000" || y[4] != "1600" || y[5] != "20000" {
			t.Fatal("量额差异应保留", x, y)
		}
	})
	q.Period = stock.Week
	q.Dates = model.DateRange{Start: dates[2], End: dates[2]}
	clipped, err := stock.Aggregate(ctx, c, fine, q, stock.Day)
	if !errors.Is(err, stock.ErrBarBoundary) || len(clipped.Result.Records) != 1 || !clipped.Result.Records[0].Value.Incomplete {
		t.Fatal("截断周被当作完整周")
	}
	q.Dates = model.DateRange{Start: dates[1], End: dates[1]}
	q.AsOf = moment(t, dates[1], "23:59").Time()
	// 没有场次时当天不能证明已经收盘，错误声明 Final 的输入应被拒绝。
	if _, err := stock.Aggregate(ctx, c, fine, q, stock.Day); !errors.Is(err, stock.ErrBarAlignment) {
		t.Fatalf("未确认收盘: %v", err)
	}
}

type partialMinutes struct {
	first stock.BarInput
}

func (p partialMinutes) FetchPage(ctx context.Context, q stock.BarRequest, cursor string) (guanchao.Page[stock.BarInput], error) {
	if cursor != "" {
		return guanchao.Page[stock.BarInput]{}, model.ErrTransport
	}
	return guanchao.Page[stock.BarInput]{Next: "next", Result: model.Result[stock.BarInput]{
		Meta: model.Provenance{Source: "missing-page", Method: model.MethodCustom, Origin: model.OriginRaw,
			Precision: model.PrecisionMinute, Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}},
		Completeness: model.Complete, Records: []model.Record[stock.BarInput]{{Value: p.first}},
	}}, nil
}

func TestInterruptedPageAndInconsistentTerms(t *testing.T) {
	q := intraday(t, "11:28", "11:30")
	ctx := context.Background()
	c := guanchao.NewClient()
	sel := guanchao.Selection{Source: "missing-page", Method: model.MethodCustom}
	scope := guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "1m", Dates: &q.Dates}
	a := minute(t, "11:29", 1200)
	if err := guanchao.Register(c, stock.BarEndpoint(), sel.Source, sel.Method, []guanchao.Scope{scope}, partialMinutes{a}); err != nil {
		t.Fatal(err)
	}
	out, err := stock.Aggregate(ctx, c, sel, q, stock.Minute1)
	if !errors.Is(err, model.ErrTransport) || !errors.Is(err, model.ErrPartial) || len(out.Result.Records) != 1 ||
		!out.Result.Records[0].Value.Incomplete || out.Result.Records[0].Value.Count != 1 || len(out.Gaps) != 1 {
		t.Fatalf("续页中断未保留前页: %v", err)
	}
	b := minute(t, "11:30", 1199)
	b.Version = "different-version"
	c, sel = native(t, q, stock.Minute1, a, b)
	out, err = stock.Aggregate(ctx, c, sel, q, stock.Minute1)
	if !errors.Is(err, stock.ErrBarTerms) || len(out.Result.Records) != 0 {
		t.Fatal("混合版本合成")
	}
	c, sel = native(t, q, stock.Minute1, a)
	q.Calendar = schedule(t, q.Dates, calendar.Day{Date: sampleDay, Status: calendar.Open})
	if _, err = stock.Aggregate(ctx, c, sel, q, stock.Minute1); !errors.Is(err, calendar.ErrSessions) {
		t.Fatal("缺场次仍合成")
	}
}

func TestIntradayRevisionAndProvisional(t *testing.T) {
	old := calendar.Day{Date: sampleDay, Status: calendar.Open, Sessions: []calendar.Session{
		{Kind: calendar.Continuous, Period: model.TimeRange{Start: moment(t, sampleDay, "13:00").Time(), End: moment(t, sampleDay, "13:05").Time()}},
	}}
	at, err := model.ParseInstant("2000-01-31T12:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	revised := calendar.Day{Date: sampleDay, Status: calendar.Open, Revised: &model.Publication{At: &at}, Sessions: []calendar.Session{
		{Kind: calendar.Continuous, Period: model.TimeRange{Start: moment(t, sampleDay, "13:03").Time(), End: moment(t, sampleDay, "13:05").Time()}},
	}}
	q := intraday(t)
	q.Calendar = schedule(t, q.Dates, old, revised)
	q.AsOf = moment(t, sampleDay, "13:04").Time().Add(30 * time.Second)
	current := minute(t, "13:05", 1198)
	current.Status = stock.Provisional
	c, sel := native(t, q, stock.Minute1, minute(t, "13:04", 1203), current)
	out, err := stock.Aggregate(context.Background(), c, sel, q, stock.Minute1)
	if err != nil || len(out.Result.Records) != 1 || len(out.Gaps) != 0 {
		t.Fatalf("场次修订: %v", err)
	}
	b := out.Result.Records[0].Value
	if b.Count != 2 || b.Status != stock.Provisional || b.Incomplete || !b.Window.Times.Start.Equal(revised.Sessions[0].Period.Start) {
		t.Fatal("使用了已被替代的场次安排或错误判定完成")
	}
}
