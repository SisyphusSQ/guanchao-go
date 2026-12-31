package signal_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/signal"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func moveDecimal(value string) *model.Decimal {
	n, err := model.ParseDecimal(value)
	if err != nil {
		panic(err)
	}
	return &n
}

func moveOrigin(id string, day model.Date) content.Origin {
	return content.Origin{
		ID: content.ID{Namespace: "fixture", Value: id, Version: "1"}, Publisher: "合成发布方",
		Published: model.Publication{Day: day, Zone: "Asia/Shanghai"},
	}
}

func moveStock() signal.MoveStock {
	return signal.MoveStock{ID: "stock-a", Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}}
}

// 使用明确标为开市的合成日历，每一个自然日都占一个样本，不能用于实际市场查询。
func moveFixture(t *testing.T, start model.Date, n int, risk security.Risk) (signal.MoveSeries, signal.MoveQuery) {
	t.Helper()
	end, _ := start.AddDays(n - 1)
	span := model.DateRange{Start: start, End: end}
	q := signal.MoveQuery{Stock: moveStock(), Dates: model.DateRange{Start: end, End: end}, AsOf: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	pub := moveOrigin("提前公布", "2022-12-01").Published
	info := calendar.Info{Market: "CN", Venue: "XSHE", Zone: "Asia/Shanghai", Source: "sessions", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: span}
	var days []calendar.Day
	var rows []signal.MoveDay
	for i := 0; i < n; i++ {
		d, _ := start.AddDays(i)
		days = append(days, calendar.Day{Date: d, Status: calendar.Open, Published: pub, Version: "1"})
		rows = append(rows, signal.MoveDay{
			StockID: q.Stock.ID, Bar: stock.DailyBar{
				ID: q.Stock.Instrument, Date: d, Basis: stock.Unadjusted, Status: stock.Final,
				Close:    model.Conversion{Normalized: model.Value{Number: moveDecimal("100"), Currency: "CNY", Unit: model.UnitCurrency}},
				Turnover: &model.Conversion{Normalized: model.Value{Number: moveDecimal("0.0025"), Unit: model.UnitRatio}},
			},
			Basis: signal.MoveBasis{
				Origin: moveOrigin(string(d), d), Board: signal.MoveMain, Trading: signal.MoveLimited, NormalSince: start, SevereSince: start,
				Previous: moveDecimal("100"), Benchmark: "深证A股指数", IndexPrevious: moveDecimal("1000"), IndexClose: moveDecimal("1000"),
			},
		})
	}
	c, err := calendar.New(info, days)
	if err != nil {
		t.Fatal(err)
	}
	h, err := security.NewHistory("history", []security.Timeline{{
		ID: q.Stock.ID, Scope: security.Scope{Market: "CN", Venue: "XSHE", Asset: "stock"},
		Listings: []security.Period[security.Listing]{{Key: "listing", Value: security.Listed, Dates: span, Published: pub}},
		Risks:    []security.Period[security.Risk]{{Key: "risk", Value: risk, Dates: span, Published: pub}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return signal.MoveSeries{Calendar: c, History: h, Days: rows}, q
}

func movePrices(days []signal.MoveDay, prices ...string) {
	for i, price := range prices {
		days[i].Bar.Close.Normalized.Number = moveDecimal(price)
		if i > 0 {
			days[i].Basis.Previous = moveDecimal(prices[i-1])
		}
	}
}

func moveRun(t *testing.T, s signal.MoveSeries, q signal.MoveQuery) signal.MoveReport {
	t.Helper()
	got, err := s.Evaluate(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func moveDetail(t *testing.T, report signal.MoveReport, id signal.MoveCondition) signal.MoveDetail {
	t.Helper()
	for _, d := range report.Details {
		if d.Rule != nil && d.Rule.Condition == id {
			return d
		}
	}
	t.Fatalf("未找到规则 %s", id)
	return signal.MoveDetail{}
}

func TestMoveMultiRuleAndReplay(t *testing.T) {
	s, q := moveFixture(t, "2026-08-01", 30, security.NoWarning)
	movePrices(s.Days[27:], "106", "113", "120")
	for _, row := range s.Days[27:] {
		row.Bar.Turnover.Normalized.Number = moveDecimal("0.075")
	}
	got := moveRun(t, s, q)
	if got.Count.Total == nil || *got.Count.Total != 2 || got.Count.Confirmed != 2 || len(got.Count.Rows) != 2 {
		t.Fatalf("计数未按规则分别保留 %+v", got.Count)
	}
	for _, row := range got.Count.Rows {
		if got.Details[row].Status != signal.MoveHit {
			t.Fatal("计数指向了非命中行")
		}
	}
	d := moveDetail(t, got, signal.MoveDeviation3)
	if d.Deviation.Cmp(*moveDecimal("20")) != 0 || len(d.Inputs) != 3 || d.Window.Start != "2026-08-28" || d.Inputs[0].Risk.Value != security.NoWarning {
		t.Fatal(d)
	}
	r := moveDetail(t, got, signal.MoveTurnover)
	if len(r.Inputs) != 8 || r.Window.Start != d.Window.Start || r.Multiple.Cmp(*moveDecimal("30")) != 0 || r.TurnoverPercent.Cmp(*moveDecimal("22.5")) != 0 {
		t.Fatal(r)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	later := s.Days[29]
	later.Bar.Date = "2026-08-31"
	s.Days = append(s.Days, s.Days[29], later)
	slices.Reverse(s.Days)
	if next := moveRun(t, s, q); !reflect.DeepEqual(got, next) {
		t.Fatal("追加、重复或乱序污染既有历史")
	}
	conflict := s.Days[1]
	conflict.Bar.Status = stock.Provisional
	s.Days = append(s.Days, conflict)
	if _, err := s.Evaluate(context.Background(), q); !errors.Is(err, stock.ErrConflict) {
		t.Fatal(err)
	}
}

func TestMoveChangeoverAndMissingInputs(t *testing.T) {
	for _, tc := range []struct {
		start   model.Date
		version string
		limit   int
		status  signal.MoveStatus
	}{
		{"2026-07-01", "2023", 12, signal.MoveHit},
		{"2026-07-04", "2026", 20, signal.MoveUnknown},
		{"2026-07-06", "2026", 20, signal.MoveMiss},
	} {
		s, q := moveFixture(t, tc.start, 3, security.OtherWarning)
		movePrices(s.Days, "104", "108", "112")
		r := moveDetail(t, moveRun(t, s, q), signal.MoveDeviation3)
		if r.Status != tc.status || r.Rule.Version != tc.version || r.Rule.Upper != tc.limit {
			t.Fatal(tc, r)
		}
	}
	for name, change := range map[string]func(*signal.MoveSeries){
		"缺基准":   func(s *signal.MoveSeries) { s.Days[1].Basis.IndexClose = nil },
		"错指数":   func(s *signal.MoveSeries) { s.Days[1].Basis.Benchmark = "深证成份指数" },
		"跨重算日":  func(s *signal.MoveSeries) { s.Days[2].Basis.NormalSince = s.Days[1].Bar.Date },
		"跨无限制日": func(s *signal.MoveSeries) { s.Days[1].Basis.Trading = signal.MoveUnlimited },
		"复权":    func(s *signal.MoveSeries) { s.Days[1].Bar.Basis = stock.Adjusted },
		"未定稿":   func(s *signal.MoveSeries) { s.Days[1].Bar.Status = stock.Provisional },
		"缺中间日":  func(s *signal.MoveSeries) { s.Days = slices.Delete(s.Days, 1, 2) },
		"未来披露":  func(s *signal.MoveSeries) { s.Days[0].Basis.Origin.Published.Day = "2026-12-10" },
		"不连续":   func(s *signal.MoveSeries) { s.Days[1].Basis.Previous = moveDecimal("75") },
	} {
		t.Run(name, func(t *testing.T) {
			s, q := moveFixture(t, "2026-08-01", 3, security.NoWarning)
			movePrices(s.Days, "106", "113", "120")
			change(&s)
			got := moveRun(t, s, q)
			if moveDetail(t, got, signal.MoveDeviation3).Status != signal.MoveUnknown || got.Count.Total != nil || got.Count.Confirmed != 0 {
				t.Fatal(got.Count)
			}
		})
	}
}

func TestMoveExactDeviationAndReset(t *testing.T) {
	s, q := moveFixture(t, "2026-08-01", 3, security.NoWarning)
	// 最末两日 121/100 - 1010/1000 = 20 个百分点，第一日不应扩大命中窗口。
	movePrices(s.Days, "100", "110", "121")
	s.Days[2].Basis.IndexClose = moveDecimal("1010")
	r := moveDetail(t, moveRun(t, s, q), signal.MoveDeviation3)
	if r.Status != signal.MoveHit || len(r.Inputs) != 2 {
		t.Fatal(r)
	}
	s.Days[2].Basis.IndexClose = moveDecimal("1010.000000001")
	if d := moveDetail(t, moveRun(t, s, q), signal.MoveDeviation3); d.Status != signal.MoveMiss {
		t.Fatal("未按精确值比较", d)
	}
	s.Days[2].Basis.IndexClose = moveDecimal("1000")
	movePrices(s.Days, "94", "87", "80")
	if d := moveDetail(t, moveRun(t, s, q), signal.MoveDeviation3); d.Status != signal.MoveHit || d.Deviation.Sign() >= 0 {
		t.Fatal(d)
	}
	movePrices(s.Days, "106", "56", "60")
	s.Days[1].Basis.ExRight = true
	s.Days[1].Basis.Previous = moveDecimal("53")
	if d := moveDetail(t, moveRun(t, s, q), signal.MoveDeviation3); d.Status != signal.MoveHit || d.Deviation.Cmp(*moveDecimal("20")) != 0 {
		t.Fatal(d)
	}
	s.Days[2].Basis.Trading = signal.MoveUnlimited
	if got := moveRun(t, s, q); len(got.Details) != 1 || got.Details[0].Status != signal.MoveExcluded {
		t.Fatal(got)
	}
}

func TestMoveBoardsAndSevere(t *testing.T) {
	for _, tc := range []struct {
		venue model.Venue
		board signal.MoveBoard
		limit int
		index string
	}{
		{"XSHG", signal.MoveMain, 20, "上证A股指数"}, {"XSHG", signal.MoveSTAR, 30, "上证科创板50成份指数"},
		{"XSHE", signal.MoveChiNext, 30, "创业板综合指数"}, {"BJSE", signal.MoveBeijing, 40, "北证50成份指数"},
	} {
		rules, err := signal.MoveRules(tc.venue, tc.board, security.NoWarning, "2026-07-06")
		if err != nil || rules[0].Upper != tc.limit || rules[0].Benchmark != tc.index || rules[0].Lower != -tc.limit {
			t.Fatal(tc, rules, err)
		}
	}
	if _, err := signal.MoveRules("BJSE", signal.MoveBeijing, security.NoWarning, "2026-07-03"); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	s, q := moveFixture(t, "2026-08-01", 10, security.NoWarning)
	movePrices(s.Days, "108", "116", "124", "133", "144", "155", "166", "177", "188", "200")
	s.Days[9].Basis.NormalSince = s.Days[9].Bar.Date
	r := moveRun(t, s, q)
	if moveDetail(t, r, signal.MoveDeviation10).Status != signal.MoveHit || moveDetail(t, r, signal.MoveDeviation3).Status != signal.MoveUnknown {
		t.Fatal(r.Count)
	}
	for _, row := range s.Days[:7] {
		row.Bar.Turnover.Normalized.Number = moveDecimal("0")
	}
	s.Days[9].Basis.NormalSince = s.Days[0].Bar.Date
	if d := moveDetail(t, moveRun(t, s, q), signal.MoveTurnover); d.Status != signal.MoveUnknown || d.Multiple != nil {
		t.Fatal(d)
	}
}
