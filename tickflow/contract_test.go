package tickflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

var (
	sz       = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}
	sh       = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600008"}
	selected = guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	daily    = stock.DailyRequest{ID: sz, Dates: model.DateRange{Start: "2024-01-02", End: "2024-01-03"}}
)

// 自编两条日线。数组位置对应上海时间 1 月 2、3 日的零点。
const rows = `{"data":{"000008.SZ":{"timestamp":[1704124800000,1704211200000],"open":[10.02,10.3],"high":[10.50,10.60],"low":[9.9,10.2],"close":[10.3,10.6],"volume":[5,3],"amount":[5100.00,3.12e3]}}}`

func reply(body string) providertest.Reply {
	return providertest.Reply{Status: http.StatusOK, Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}}, Body: body}
}

func setup(r *providertest.Recorder) (*guanchao.Client, error) {
	return tickflow.NewClient(tickflow.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{sz, sh}})
}

func TestDailyContract(t *testing.T) {
	suite := providertest.Suite[stock.DailyRequest, stock.DailyInput]{Endpoint: stock.DailyEndpoint(), Selection: selected, Setup: setup}
	type tc = providertest.Case[stock.DailyRequest, stock.DailyInput]
	tests := []tc{
		{Name: "ok", Request: daily, Replies: []providertest.Reply{reply(rows)}, WantRows: 2, WantState: model.Complete,
			Inspect: func(r model.Result[stock.DailyInput], err error) error {
				a, b := r.Records[0].Value, r.Records[1].Value
				if r.Meta.Origin != model.OriginRaw || r.Meta.Collected == nil ||
					a.Version != tickflow.Version || a.Basis != stock.Unadjusted || a.Status != stock.Provisional ||
					a.Amount.Number.String() != "5100.00" || b.Amount.Number.String() != "3120" ||
					a.Volume.Unit != model.UnitLot || a.Lot.Multiplier.String() != "100" || a.Close.Currency != model.CurrencyCNY {
					return errors.New("口径")
				}
				return nil
			}},
		{Name: "denied", Request: daily, Replies: []providertest.Reply{{Status: http.StatusForbidden}}, WantState: model.Failed, WantError: model.ErrUnauthorized},
		{Name: "limited", Request: daily, Replies: []providertest.Reply{{Status: http.StatusTooManyRequests}}, WantState: model.Failed, WantError: model.ErrRateLimited},
		{Name: "redirect", Request: daily, Replies: []providertest.Reply{{Status: http.StatusFound}}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "truncated", Request: daily, Replies: []providertest.Reply{reply(rows[:len(rows)-1])}, WantState: model.Failed, WantError: model.ErrParse},
		{Name: "bad-cell", Request: daily, Replies: []providertest.Reply{reply(strings.Replace(rows, "5100.00", `"private-value"`, 1))},
			WantRows: 1, WantState: model.Partial, WantError: model.ErrData,
			Inspect: func(r model.Result[stock.DailyInput], err error) error {
				raw, e := json.Marshal(r.Failures)
				if e != nil || strings.Contains(string(raw)+fmt.Sprint(err), "private-value") ||
					len(r.Failures) != 1 || r.Failures[0].Object != "amount" ||
					r.Failures[0].Coverage.Dates.Start != daily.Dates.Start || r.Records[0].Value.Date != daily.Dates.End {
					return errors.New("定位")
				}
				return nil
			}},
	}
	for _, defect := range []struct{ name, find, replace string }{
		{"unknown-id", "000008.SZ", "600008.SH"},
		{"multiple-ids", `"000008.SZ"`, `"600008.SH":{},"000008.SZ"`},
		{"missing", "amount", "other"}, {"misaligned", "5,3", "5"}, {"nonmidnight", "1704124800000", "1704124800001"},
		{"outside", "1704124800000", "1704038400000"}, {"duplicate", `"volume":`, `"volume":[],"volume":`},
		{"wrong-basis", `"high":`, `"adjust":"forward","high":`},
	} {
		fixture := reply(strings.Replace(rows, defect.find, defect.replace, 1))
		tests = append(tests, tc{Name: defect.name, Request: daily, Replies: []providertest.Reply{fixture},
			WantState: model.Failed, WantError: model.ErrProtocol})
	}
	if err := suite.Run(context.Background(), tests...); err != nil {
		t.Fatal(err)
	}
}

func period(t *testing.T, id model.InstrumentID, unit stock.Period, end model.Date) stock.BarRequest {
	t.Helper()
	dates := model.DateRange{Start: "2024-01-01", End: end}
	var days []calendar.Day
	for d := dates.Start; d <= dates.End; {
		day := calendar.Day{Date: d, Status: calendar.Open, Published: model.Publication{Day: "2023-12-26", Zone: "Asia/Shanghai"}}
		parsed, err := time.Parse(time.DateOnly, string(d))
		if err != nil {
			t.Fatal(err)
		}
		if d == dates.Start {
			day.Status = calendar.Holiday
		} else if parsed.Weekday() == time.Saturday || parsed.Weekday() == time.Sunday {
			day.Status = calendar.Weekend
		}
		days = append(days, day)
		d, err = d.AddDays(1)
		if err != nil {
			t.Fatal(err)
		}
	}
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "fixture-days", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: dates}, days)
	if err != nil {
		t.Fatal(err)
	}
	return stock.BarRequest{ID: id, Period: unit, Dates: dates, Calendar: cal, AsOf: time.Date(2024, 2, 15, 0, 0, 0, 0, time.UTC)}
}

func barBody(stamp int64) string {
	return fmt.Sprintf(`{"data":{"600008.SH":{"timestamp":[%d],"open":[11],"high":[12],"low":[10],"close":[11.5],"volume":[9],"amount":[10200.00]}}}`, stamp)
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWindowAndLabels(t *testing.T) {
	for _, win := range []struct {
		p          stock.Period
		end, stamp model.Date
		freq       string
	}{
		{stock.Week, "2024-01-07", "2024-01-05", "1w"}, {stock.Month, "2024-01-31", "2024-01-31", "1M"},
	} {
		t.Run(win.freq, func(t *testing.T) {
			q := period(t, sh, win.p, win.end)
			loc := time.FixedZone("Shanghai", 8*3600)
			last, _ := time.ParseInLocation(time.DateOnly, string(win.end), loc)
			at, _ := time.ParseInLocation(time.DateOnly, string(win.stamp), loc)
			r := providertest.NewRecorder(time.Time{}, reply(barBody(at.UnixMilli())))
			tr := transport(func(req *http.Request) (*http.Response, error) {
				args := req.URL.Query()
				if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.Host != "free-api.tickflow.org" ||
					req.URL.Path != "/v1/klines/batch" || args.Get("symbols") != "600008.SH" ||
					args.Get("period") != win.freq || args.Get("adjust") != "none" || args.Get("count") != "2" ||
					args.Get("start_time") != "1704038400000" || args.Get("end_time") != fmt.Sprint(last.AddDate(0, 0, 1).UnixMilli()-1) ||
					req.Header.Get("x-api-key") != "" || req.Header.Get("Authorization") != "" {
					t.Fatal("匿名地址、原价、周期或边界错误")
				}
				return r.RoundTrip(req)
			})
			client, err := tickflow.NewClient(tickflow.Config{Transport: tr, ConfirmedCNY: []model.InstrumentID{sh}})
			if err != nil {
				t.Fatal(err)
			}
			got, err := stock.QueryBars(context.Background(), client, selected, q)
			if err != nil || len(got.Result.Records) != 1 || got.Result.Meta.Origin != model.OriginRaw || len(r.Calls()) != 1 {
				t.Fatalf("原生查询 %v", err)
			}
			b := got.Result.Records[0].Value
			if b.Label != stock.EndLabel || b.Date != win.stamp || b.Period != win.p || b.Window.Dates != q.Dates ||
				b.Status != stock.Provisional || b.Volume.Normalized.Number.String() != "900" ||
				b.Amount.Normalized.Number.String() != "10200.00" {
				t.Fatal("端点、单位或完成状态")
			}
		})
	}
}

func TestNoRequestOutsideScope(t *testing.T) {
	r := providertest.NewRecorder(time.Time{})
	client, err := setup(r)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sel := selected
	sel.Use = ""
	if _, err := stock.QueryDaily(ctx, client, sel, daily); err == nil {
		t.Fatal("缺失用途")
	}
	for _, tc := range []struct {
		name   string
		change func(*stock.DailyRequest)
		want   error
	}{
		{"unknown", func(q *stock.DailyRequest) { q.ID.Code = "000009" }, model.ErrUnsupported},
		{"before", func(q *stock.DailyRequest) { q.Dates.Start = "2023-12-29" }, model.ErrNotCovered},
		{"future", func(q *stock.DailyRequest) { q.Dates.End = "9999-12-31" }, model.ErrNotCovered},
	} {
		q := daily
		tc.change(&q)
		if _, err := stock.QueryDaily(ctx, client, selected, q); !errors.Is(err, tc.want) {
			t.Fatalf("%s %v", tc.name, err)
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*stock.BarRequest)
		want   error
	}{
		{"minutes", func(q *stock.BarRequest) { q.Period = stock.Minute5 }, model.ErrUnsupported},
		{"partial-week", func(q *stock.BarRequest) { q.Dates.End = "2024-01-05" }, stock.ErrBarBoundary},
		{"partial-month", func(q *stock.BarRequest) { q.Period = stock.Month }, stock.ErrBarBoundary},
		{"as-of", func(q *stock.BarRequest) { q.AsOf = time.Date(2024, 1, 7, 12, 0, 0, 0, time.UTC) }, stock.ErrBarBoundary},
	} {
		q := period(t, sh, stock.Week, "2024-01-31")
		q.Dates.End = "2024-01-07"
		tc.change(&q)
		if _, err := stock.QueryBars(ctx, client, selected, q); !errors.Is(err, tc.want) {
			t.Fatalf("%s %v", tc.name, err)
		}
	}
	// 原生端点会核对 AsOf。通过日线合成时也不能把事后完整的周五日线给午间回放。
	q := period(t, sh, stock.Week, "2024-01-07")
	q.Dates.End = "2024-01-05"
	q.AsOf = time.Date(2024, 1, 5, 4, 0, 0, 0, time.UTC)
	if _, err := stock.Aggregate(ctx, client, selected, q, stock.Day); !errors.Is(err, stock.ErrBarBoundary) {
		t.Fatalf("盘中读取了当日历史日线 %v", err)
	}
	if len(r.Calls()) != 0 {
		t.Fatal("越界请求联网")
	}
}

func TestMissingOrInvalidDay(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
		missing    int
	}{
		{"missing", rows, stock.ErrMissingDay, 1},
		{"invalid", strings.Replace(rows, "5100.00", "null", 1), stock.ErrInvalidDailyRow, 0},
	} {
		c, err := setup(providertest.NewRecorder(time.Time{}, reply(tc.body)))
		if err != nil {
			t.Fatal(err)
		}
		q := daily
		q.Expected = []model.Date{q.Dates.Start, q.Dates.End}
		if tc.missing != 0 {
			q.Dates.End = "2024-01-04"
			q.Expected = append(q.Expected, q.Dates.End)
		}
		r, err := stock.QueryDaily(context.Background(), c, selected, q)
		if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(r.Gaps) != tc.missing {
			t.Fatalf("%s 缺%d行 %v", tc.name, len(r.Gaps), err)
		}
	}
}

func TestRejectMisalignedOrTruncatedBars(t *testing.T) {
	ctx := context.Background()
	q := period(t, sh, stock.Week, "2024-01-07")
	// 错将周二当末个应报日；另一个样本比自然周数量多一条，触及请求上限。
	for _, tc := range []struct {
		body string
		want error
	}{
		{barBody(1704124800000), stock.ErrBarAlignment},
		{strings.Replace(rows, "000008.SZ", "600008.SH", 1), stock.ErrSourceLimit},
	} {
		c, err := setup(providertest.NewRecorder(time.Time{}, reply(tc.body)))
		if err != nil {
			t.Fatal(err)
		}
		r, err := stock.QueryBars(ctx, c, selected, q)
		if !errors.Is(err, tc.want) || len(r.Result.Records) != 0 {
			t.Fatalf("意外接受错误条目 %v", err)
		}
	}
}

func TestDailyInputKeepsBarGaps(t *testing.T) {
	// 周二、三有日线，周四、五缺行。省略的日期没有停牌依据。
	client, err := setup(providertest.NewRecorder(time.Time{}, reply(rows)))
	if err != nil {
		t.Fatal(err)
	}
	q := period(t, sz, stock.Week, "2024-01-07")
	out, err := stock.Aggregate(context.Background(), client, selected, q, stock.Day)
	if !errors.Is(err, stock.ErrBarGap) || len(out.Gaps) != 2 || len(out.Result.Records) != 1 ||
		out.Input.Source != tickflow.Source || out.Result.Meta.Origin != model.OriginDerived {
		t.Fatalf("合成应保留两日缺口 %v", err)
	}
	b := out.Result.Records[0].Value
	if b.Count != 2 || !b.Incomplete || b.Status != stock.Provisional || b.Volume.Normalized.Number.String() != "800" ||
		b.Amount.Normalized.Number.String() != "8220.00" {
		t.Fatal("部分合成的参与行、状态或量额错误")
	}
}
