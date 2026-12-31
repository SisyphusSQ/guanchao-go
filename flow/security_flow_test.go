package flow_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var flowSelection = guanchao.Selection{Source: "synthetic-flow", Method: model.MethodCustom}

func publicDay(d model.Date) flow.FlowEvidence {
	return flow.FlowEvidence{Publisher: "synthetic", Reference: "sample", Version: "v1", Published: model.Publication{Day: d, Zone: "Asia/Shanghai"}}
}

func flowCalendar(t *testing.T, venue model.Venue, days []calendar.Day) *calendar.Calendar {
	t.Helper()
	for i := range days {
		days[i].Published = publicDay("2020-01-01").Published
	}
	c, err := calendar.New(calendar.Info{Market: model.MarketCN, Venue: venue, Zone: "Asia/Shanghai", Source: "synthetic", Method: model.MethodCustom,
		Origin: model.OriginRaw, Dates: model.DateRange{Start: days[0].Date, End: days[len(days)-1].Date}}, days)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func flowClient(t *testing.T, rows ...flow.OrderFlow) *guanchao.Client {
	t.Helper()
	src, err := flow.NewSecurityFlowSource(flowSelection.Source, 17, rows...)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err := src.Register(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func orderDay(t *testing.T, d model.Date) flow.OrderFlow {
	t.Helper()
	return flow.OrderFlow{
		ID:    model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "DEMO"},
		Point: flow.FlowPoint{Date: d}, Frequency: flow.Daily, Evidence: publicDay(d),
		Definition: flow.OrderDefinition{Band: "大单", Criteria: "单笔金额 >= 50万元", Direction: "主动买入减主动卖出", Method: "test-v1", Currency: model.CurrencyCNY, Kind: flow.Estimate},
		Amounts:    flow.Amounts{Buy: value(t, "0.02", model.UnitTenThousand, model.CurrencyCNY), Sell: value(t, "100", model.UnitCurrency, model.CurrencyCNY)},
		Turnover:   value(t, "500", model.UnitCurrency, model.CurrencyCNY)}
}

func TestSecurityFlow120DayWindow(t *testing.T) {
	// 合成日历在 123 个自然日中安排三个休市日，含截止日。
	var days []calendar.Day
	var rows []flow.OrderFlow
	for i := range 123 {
		d, err := model.Date("2024-01-01").AddDays(i)
		if err != nil {
			t.Fatal(err)
		}
		status := calendar.Open
		if i == 10 || i == 11 || i == 122 {
			status = calendar.Closed
		} else {
			rows = append(rows, orderDay(t, d))
		}
		days = append(days, calendar.Day{Date: d, Status: status})
	}
	cal := flowCalendar(t, model.VenueXSHG, days)
	end := days[len(days)-1].Date
	asOf := time.Date(2024, 5, 10, 0, 0, 0, 0, time.UTC)
	dates, err := flow.TradingWindow(cal, end, 120, asOf)
	if err != nil || dates.Start != days[0].Date || dates.End != days[121].Date {
		t.Fatalf("窗口错误 %v %v", dates, err)
	}
	req := flow.SecurityFlowRequest{ID: rows[0].ID, Frequency: flow.Daily, Dates: dates, Band: "大单"}
	q := flow.SecurityFlowQuery{SecurityFlowRequest: req, AsOf: asOf, Calendar: cal}
	query := func(client *guanchao.Client) (flow.SecurityFlowReport, error) {
		return flow.QuerySecurityFlows(context.Background(), client, flowSelection, q)
	}
	all := flowClient(t, append(rows, rows[0])...)
	r, err := query(all)
	if err != nil || r.Expected != 120 || len(r.Result.Records) != 120 || r.Window == nil ||
		r.Window.Net.String() != "12000" || r.Window.Turnover.String() != "60000" {
		t.Fatalf("未得到 120 日窗口 %v %+v", err, r.Window)
	}
	if _, err = flow.TradingWindow(cal, end, 121, asOf); !errors.Is(err, calendar.ErrOutside) {
		t.Fatal("虚报上界外交易日")
	}
	r, err = query(flowClient(t, rows[3:]...))
	if !errors.Is(err, model.ErrPartial) || len(r.Gaps) != 3 || r.Gaps[0].Point.Date != dates.Start || len(r.Result.Records) != 117 || r.Window != nil {
		t.Fatal("截短窗口仍作完整合计")
	}
	rows[15].Definition.Criteria = "单笔金额 >= 70万元"
	r, err = query(flowClient(t, rows...))
	if !errors.Is(err, flow.ErrFlowMethod) || r.Window != nil || len(r.Result.Records) != 120 {
		t.Fatal("跨定义计算")
	}
	q.Calendar = flowCalendar(t, model.VenueXSHG, append(days[:20:20], days[21:]...))
	r, err = query(all)
	if !errors.Is(err, calendar.ErrGap) || r.ScheduleKnown || r.Window != nil || r.Gaps[0].Point.Date != days[20].Date {
		t.Fatal("跳过未知日历")
	}
}

func TestSecurityFlowETFAndMinute(t *testing.T) {
	d := model.Date("2024-03-01")
	day := orderDay(t, d)
	day.ID.Asset = model.AssetETF
	stock := orderDay(t, d)
	stock.Amounts.Sell = stock.Amounts.Buy
	t1 := time.Date(2024, 3, 1, 3, 29, 0, 0, time.UTC)
	t2 := time.Date(2024, 3, 1, 5, 0, 0, 0, time.UTC)
	minutes := []calendar.Session{
		{Kind: calendar.Continuous, Period: model.TimeRange{Start: t1, End: t1.Add(time.Minute)}},
		{Kind: calendar.Continuous, Period: model.TimeRange{Start: t2, End: t2.Add(time.Minute)}},
	}
	cal := flowCalendar(t, day.ID.Venue, []calendar.Day{{Date: d, Status: calendar.Open, Sessions: minutes}})
	a, b := day, day
	a.Frequency, a.Point.At = flow.PerMinute, t1
	b.Frequency, b.Point.At = flow.PerMinute, t2
	b.Amounts.ReportedNet = value(t, "100", model.UnitCurrency, model.CurrencyCNY)
	q := flow.SecurityFlowQuery{SecurityFlowRequest: flow.SecurityFlowRequest{ID: day.ID, Dates: model.DateRange{Start: d, End: d}, Band: "大单", Frequency: flow.PerMinute}, Calendar: cal, AsOf: t2.AddDate(0, 0, 1)}
	query := func(c *guanchao.Client) (flow.SecurityFlowReport, error) {
		return flow.QuerySecurityFlows(context.Background(), c, flowSelection, q)
	}
	if r, err := query(flowClient(t, day)); !errors.Is(err, model.ErrNotCovered) || r.Expected != 2 || len(r.Result.Records) != 0 || r.Window != nil {
		t.Fatal("从日频造分钟", err)
	}
	c := flowClient(t, day, a, b, stock)
	r, err := query(c)
	if err != nil || r.Window == nil || r.Window.Net.String() != "200" || r.Expected != 2 ||
		r.Result.Records[0].Value.Raw.ID != day.ID || r.Result.Records[0].Meta.Source != flowSelection.Source {
		t.Fatal("分钟午休或身份", err)
	}
	b.Point.At = t1.Add(3 * time.Minute)
	if r, err = query(flowClient(t, a, b)); !errors.Is(err, calendar.ErrOutsideSession) || r.Window != nil {
		t.Fatal("午休成交或缺分钟")
	}
	b.Point.At = t2
	b.Amounts.ReportedNet = value(t, "0", model.UnitCurrency, model.CurrencyCNY)
	if r, err = query(flowClient(t, a, b)); !errors.Is(err, flow.ErrFlowConflict) || r.Window != nil || r.Result.Records[1].Value.Net != nil {
		t.Fatal("实报与两侧不符")
	}
	q.Frequency = flow.Daily
	if r, err = query(c); err != nil || r.Window.Net.String() != "100" {
		t.Fatal("ETF 日和分钟串用", err)
	}
	q.ID = stock.ID
	if r, err = query(c); err != nil || r.Window.Net.Sign() != 0 {
		t.Fatal("真实净零被当缺报", err)
	}
	q.ID = day.ID
	q.Frequency = flow.Snapshot
	a.Frequency, b.Frequency = flow.Snapshot, flow.Snapshot
	b.Amounts.ReportedNet = nil
	if r, err = query(flowClient(t, a, b)); err != nil || r.Window != nil || len(r.Result.Records) != 2 {
		t.Fatal("累计值被累加", err)
	}
}

func TestSecurityFlowSourcesAndTruncatedPages(t *testing.T) {
	ctx := context.Background()
	row := orderDay(t, "2024-02-29")
	cal := flowCalendar(t, row.ID.Venue, []calendar.Day{{Date: row.Point.Date, Status: calendar.Open}})
	q := flow.SecurityFlowQuery{Calendar: cal, AsOf: time.Date(2024, 3, 10, 0, 0, 0, 0, time.UTC),
		SecurityFlowRequest: flow.SecurityFlowRequest{ID: row.ID, Dates: model.DateRange{Start: row.Point.Date, End: row.Point.Date}, Frequency: flow.Daily, Band: row.Definition.Band}}
	changed := row
	changed.Evidence = publicDay("2024-03-01")
	changed.Evidence.Version, changed.Evidence.Replaces = "fix", "v1"
	changed.Amounts.Sell = changed.Amounts.Buy
	one, err := flow.NewSecurityFlowSource(flowSelection.Source, 1, row, changed)
	if err != nil {
		t.Fatal(err)
	}
	limited := guanchao.NewClient(guanchao.WithPageLimit(1))
	if err = one.Register(limited); err != nil {
		t.Fatal(err)
	}
	r, err := flow.QuerySecurityFlows(ctx, limited, flowSelection, q)
	if !errors.Is(err, guanchao.ErrPageLimit) || r.Window != nil || r.Result.Completeness != model.Partial {
		t.Fatal("漏页仍选版", err)
	}
	other := guanchao.Selection{Source: "other-flow", Method: model.MethodCustom}
	row.Definition.Criteria = "单笔超过 100 万元"
	row.Evidence.Publisher = "other"
	two, err := flow.NewSecurityFlowSource(other.Source, 1, row)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err = one.Register(c); err != nil {
		t.Fatal(err)
	}
	if err = two.Register(c); err != nil {
		t.Fatal(err)
	}
	r, err = flow.QuerySecurityFlows(ctx, c, flowSelection, q)
	if err != nil || r.Window == nil || r.Window.Net.Sign() != 0 || r.Window.Meta.Origin != model.OriginDerived || r.Window.Meta.Source != flowSelection.Source {
		t.Fatal("更正数据或本地计算来源错误", err)
	}
	r, err = flow.QuerySecurityFlows(ctx, c, other, q)
	if err != nil || r.Window == nil || r.Window.Net.String() != "100" || r.Window.Definition.Criteria != row.Definition.Criteria || r.Window.Publisher != "other" {
		t.Fatal("同名分档串用", err)
	}
	row.Point.Date = "2024-02-30"
	if _, err = flow.NewSecurityFlowSource(other.Source, 1, row); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("非法日期")
	}
}

func TestFlowOriginalRowsAcrossStocks(t *testing.T) {
	ctx := context.Background()
	row := orderDay(t, "2024-02-29")
	q := flow.SecurityFlowRequest{ID: row.ID, Dates: model.DateRange{Start: row.Point.Date, End: row.Point.Date}, Frequency: flow.Daily, Band: row.Definition.Band}
	other, differentBand, changed := row, row, row
	other.ID.Code = "OTHER"
	differentBand.Definition.Band = "小单"
	changed.Evidence = publicDay("2024-03-01")
	changed.Evidence.Version, changed.Evidence.Replaces = "revision", "v1"
	changed.Amounts.Sell = changed.Amounts.Buy
	src, err := flow.NewSecurityFlowSource(flowSelection.Source, 1, other, row, differentBand, other, changed)
	if err != nil {
		t.Fatal(err)
	}
	page, err := src.FetchPage(ctx, q, "")
	if err != nil || page.Next != "5" || len(page.Result.Records) != 1 || page.Result.Records[0].Value.Evidence.Version != "v1" {
		t.Fatal(page, err)
	}
	next, err := src.FetchPage(ctx, q, page.Next)
	if err != nil || next.Next != "" || len(next.Result.Records) != 1 || next.Result.Records[0].Value.Evidence.Version != "revision" {
		t.Fatal(next, err)
	}
	c := guanchao.NewClient()
	if err := src.Register(c); err != nil {
		t.Fatal(err)
	}
	query := flow.SecurityFlowQuery{SecurityFlowRequest: q, AsOf: time.Date(2024, 3, 3, 1, 0, 0, 0, time.UTC),
		Calendar: flowCalendar(t, row.ID.Venue, []calendar.Day{{Date: row.Point.Date, Status: calendar.Open}})}
	report, err := flow.QuerySecurityFlows(ctx, c, flowSelection, query)
	if err != nil || report.Window == nil || report.Window.Net.Sign() != 0 {
		t.Fatal(report, err)
	}
	query.ID.Code = "UNKNOWN"
	report, err = flow.QuerySecurityFlows(ctx, c, flowSelection, query)
	if !errors.Is(err, model.ErrNotCovered) || len(report.Gaps) != 1 || report.Gaps[0].Point.Date != row.Point.Date || report.Expected != 1 {
		t.Fatal(report, err)
	}
}

func TestSecurityFlowDailyClose(t *testing.T) {
	const d model.Date = "2025-03-18"
	at := func(hm string) model.Instant {
		t.Helper()
		i, err := model.ParseInstant("2025-03-18T" + hm + ":00+08:00")
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	session := func(start, end string) calendar.Session {
		return calendar.Session{Kind: calendar.Continuous, Period: model.TimeRange{Start: at(start).Time(), End: at(end).Time()}}
	}
	before := calendar.Day{Date: d, Status: calendar.Open, Version: "regular",
		Sessions: []calendar.Session{session("09:30", "11:30"), session("13:00", "15:00")}}
	after := before
	notice := at("14:00")
	after.Version, after.Revised = "extended", &model.Publication{At: &notice}
	after.Sessions = []calendar.Session{before.Sessions[0], session("13:00", "15:30")}

	// 午休时的原报和原定收市时的更正均早于实际收市。最后一版恰好在延时收市时披露。
	report := func(hm, version, replaces string) flow.OrderFlow {
		row := orderDay(t, d)
		row.ID.Asset = model.AssetETF
		stamp := at(hm)
		row.Evidence.Published = model.Publication{At: &stamp}
		row.Evidence.Version, row.Evidence.Replaces = version, replaces
		return row
	}
	lunch, regular, final := report("11:40", "v1", ""), report("15:00", "v2", "v1"), report("15:30", "v3", "v2")
	final.Amounts.Sell = final.Amounts.Buy
	client := flowClient(t, final, lunch, regular)
	q := flow.SecurityFlowQuery{Calendar: flowCalendar(t, final.ID.Venue, []calendar.Day{before, after}),
		SecurityFlowRequest: flow.SecurityFlowRequest{ID: final.ID, Dates: model.DateRange{Start: d, End: d}, Frequency: flow.Daily, Band: final.Definition.Band}}
	for _, early := range []flow.OrderFlow{lunch, regular} {
		q.AsOf = early.Evidence.Published.At.Time()
		r, err := flow.QuerySecurityFlows(context.Background(), client, flowSelection, q)
		if !errors.Is(err, model.ErrInvalidTime) || r.Window != nil || r.Result.Completeness != model.Partial ||
			len(r.Gaps) != 1 || r.Gaps[0].Point.Date != d || len(r.Result.Records) != 1 ||
			r.Result.Records[0].Value.Raw.Evidence.Version != early.Evidence.Version {
			t.Fatal("收市前日值应保留原报和时间缺口", r, err)
		}
	}
	q.AsOf = final.Evidence.Published.At.Time()
	r, err := flow.QuerySecurityFlows(context.Background(), client, flowSelection, q)
	if err != nil || r.Window == nil || r.Window.Net.Sign() != 0 {
		t.Fatal("收市时更正的净零应进入窗口", r, err)
	}
}
