package flow_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var blockSelection = guanchao.Selection{Source: "sample-blocks", Method: model.MethodCustom}

func value(t *testing.T, s string, unit model.Unit, ccy model.Currency) *model.Value {
	t.Helper()
	v, err := model.ParseValue(s, unit, ccy, "--")
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

func blocks(t *testing.T) (flow.BlockQuery, flow.BlockInput, flow.BlockBenchmark) {
	t.Helper()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "DEMOB"}
	day := model.Date("2000-01-31")
	pub := model.Publication{Day: day, Zone: "Asia/Shanghai"}
	base := flow.PremiumBase{Date: day, Kind: flow.ReferenceClose}
	b := flow.BlockInput{ID: id, Date: day, TradeID: "A", Buyer: "营业部甲", Seller: "营业部乙", Published: pub,
		Currency: model.CurrencyCNY, Basis: stock.Unadjusted, Trading: security.NoHalt,
		Price: value(t, "975", model.UnitCent, model.CurrencyCNY), Quantity: value(t, "1.2", model.UnitTenThousandShares, ""),
		Amount:   value(t, "11.7", model.UnitTenThousand, model.CurrencyCNY),
		Reported: &flow.ReportedPremium{Rate: *value(t, "2.5%", model.UnitPercent, ""), Base: &base, Sign: flow.PositiveDiscount}}
	benchmark := flow.BlockBenchmark{Target: base, Quote: &flow.BlockQuote{ID: id, Date: day, Kind: flow.ReferenceClose,
		Price: value(t, "10", model.UnitCurrency, model.CurrencyCNY), Basis: stock.Unadjusted, Status: stock.Final,
		Source: "sample-reference", Trading: security.NoHalt, Published: pub}}
	q := flow.BlockQuery{BlockRequest: flow.BlockRequest{Venue: id.Venue, ID: id, Dates: model.DateRange{Start: day, End: day}},
		AsOf:       time.Date(2000, 2, 1, 0, 0, 0, 0, time.UTC),
		Benchmarks: map[flow.BlockDay]flow.BlockBenchmark{{ID: id, Date: day}: benchmark}}
	return q, b, benchmark
}

func blockClient(t *testing.T, complete bool, rows ...flow.BlockInput) *guanchao.Client {
	t.Helper()
	c := guanchao.NewClient()
	a := flow.BlockSeries{Venue: rows[0].ID.Venue, Dates: model.DateRange{Start: "2000-01-28", End: "2000-01-31"}, Complete: complete, Rows: rows}
	s, err := flow.NewBlockSource(blockSelection.Source, 1, a)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Register(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBlocksPreserveIdenticalTradesAndOverlappingPages(t *testing.T) {
	q, a, _ := blocks(t)
	b, c, other, earlier := a, a, a, a
	b.TradeID = "B"
	c.TradeID, c.Evidence, c.Amount = "", "report-2-row-3", nil
	earlier.Date = "2000-01-28"
	other.ID.Code = "OTHER"
	client := blockClient(t, true, a, b, a, c, other, c, earlier)
	*a.Amount.Number = model.DecimalFromInt(9)
	*a.Reported.Rate.Number = model.DecimalFromInt(9)
	got, err := flow.QueryBlocks(context.Background(), client, blockSelection, q)
	if err != nil || len(got.Result.Records) != 3 || len(got.Duplicates) != 2 || len(got.Totals) != 1 {
		t.Fatalf("跨页重叠 %v", err)
	}
	total := got.Totals[0]
	if total.Count != 3 || total.Amount.Missing != 1 {
		t.Fatal("不能由量价、营业部或缺少实报金额认定重复")
	}
	expect(t, total.Quantity.Known, 36000)
	expect(t, total.Amount.Known, 234000)
	expect(t, total.ComputedAmount.Known, 351000)
	for _, r := range got.Result.Records {
		tr := r.Value
		if tr.Raw.Reported.Sign != flow.PositiveDiscount || tr.Raw.Reported.Rate.Number.String() != "2.5" ||
			tr.Premium.Status != flow.PremiumReady || tr.Premium.Rate.String() != "-0.02500000" ||
			tr.Premium.Quote.Source != "sample-reference" {
			t.Fatal("来源折价率与复算小数比率必须分列")
		}
		if tr.Amount != nil {
			expect(t, tr.Difference, 0)
		}
	}
	q.ID = model.InstrumentID{}
	q.Dates.Start = "2000-01-28"
	market, err := flow.QueryBlocks(context.Background(), client, blockSelection, q)
	if err != nil || len(market.Totals) != 3 || !reflect.DeepEqual(market.Totals[1], total) {
		t.Fatalf("同号不同日或不同证券被合并 %v", err)
	}
}

func TestBlockIdentityAndVisibleConflicts(t *testing.T) {
	q, a, _ := blocks(t)
	b, bad, change := a, a, a
	b.TradeID = ""
	bad.TradeID = "bad"
	bad.Quantity = value(t, "200", model.UnitFundShare, "")
	change.Published.Day = "2000-02-02"
	change.Amount = value(t, "11.61", model.UnitTenThousand, model.CurrencyCNY)
	client := blockClient(t, false, a, b, change, change, b, bad)
	r, err := flow.QueryBlocks(context.Background(), client, blockSelection, q)
	if !errors.Is(err, flow.ErrBlockCoverage) || !errors.Is(err, flow.ErrBlockIdentity) || !errors.Is(err, model.ErrUnitMismatch) ||
		len(r.Invalid) != 1 || len(r.Conflicts) != 0 || len(r.Duplicates) != 0 || r.Totals[0].Count != 1 ||
		r.Totals[0].Unidentified != 2 || len(r.Result.Records) != 3 || r.Result.Validate() != nil {
		t.Fatalf("未来冲突不得泄露，无身份原始行保留但不能增加确定笔数 %v", err)
	}
	q.AsOf = q.AsOf.Add(24 * time.Hour)
	r, err = flow.QueryBlocks(context.Background(), client, blockSelection, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Conflicts) != 0 {
		t.Fatal("日期级披露当天不应提前采用")
	}
	q.AsOf = q.AsOf.Add(24 * time.Hour)
	r, err = flow.QueryBlocks(context.Background(), client, blockSelection, q)
	if !errors.Is(err, flow.ErrBlockConflict) || len(r.Conflicts) != 1 || len(r.Conflicts[0]) != 2 || len(r.Duplicates) != 1 ||
		r.Totals[0].Count != 0 || r.Totals[0].Amount.Known != nil {
		t.Fatalf("同笔矛盾不能按到达顺序选择 %v", err)
	}
}

func TestBlockUnavailablePremiumRetainsTrade(t *testing.T) {
	for _, tt := range []struct {
		want   flow.PremiumStatus
		change func(*flow.BlockInput, *flow.BlockBenchmark)
	}{
		{flow.BenchmarkMissing, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote = nil }},
		{flow.PremiumHalted, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote.Trading = security.Halted }},
		{flow.PremiumHalted, func(b *flow.BlockInput, _ *flow.BlockBenchmark) { b.Trading = security.Halted }},
		{flow.BenchmarkZero, func(_ *flow.BlockInput, r *flow.BlockBenchmark) {
			r.Quote.Price = value(t, "0", model.UnitCurrency, model.CurrencyCNY)
		}},
		{flow.PremiumBasisMismatch, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote.Basis = stock.Adjusted }},
		{flow.PremiumBasisMismatch, func(b *flow.BlockInput, _ *flow.BlockBenchmark) { b.Basis = "" }},
		{flow.PremiumCurrencyMismatch, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote.Price.Currency = model.CurrencyHKD }},
		{flow.BenchmarkWrongDate, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote.Date = "2000-01-28" }},
		{flow.BenchmarkWrongSecurity, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote.ID.Code = "OTHER" }},
		{flow.BenchmarkWrongKind, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Target.Kind = flow.ReferenceOpen }},
		{flow.BenchmarkNotFinal, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote.Status = stock.Provisional }},
		{flow.BenchmarkTimeUnknown, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote.Published.Day = "2000-02-01" }},
		{flow.BenchmarkUnpublished, func(_ *flow.BlockInput, r *flow.BlockBenchmark) { r.Quote.Published.Day = "2000-02-02" }},
	} {
		t.Run(string(tt.want), func(t *testing.T) {
			q, b, ref := blocks(t)
			tt.change(&b, &ref)
			q.Benchmarks[flow.BlockDay{ID: b.ID, Date: b.Date}] = ref
			got, err := flow.QueryBlocks(context.Background(), blockClient(t, true, b), blockSelection, q)
			if err != nil || len(got.Result.Records) != 1 || got.Totals[0].Count != 1 {
				t.Fatalf("原成交缺失 %v", err)
			}
			tr := got.Result.Records[0].Value
			if tr.Premium.Status != tt.want || tr.Premium.Rate != nil || !reflect.DeepEqual(tr.Raw, b) {
				t.Fatalf("错误状态 %s", tr.Premium.Status)
			}
			if (tt.want == flow.BenchmarkTimeUnknown || tt.want == flow.BenchmarkUnpublished) && tr.Premium.Quote != nil {
				t.Fatal("未来基准泄漏")
			}
		})
	}
}

func TestBlockIndependentDailyAndRounding(t *testing.T) {
	q, b, ref := blocks(t)
	bar := stock.DailyBar{ID: b.ID, Date: "2000-01-28", Basis: stock.Unadjusted, Status: stock.Final, Version: "v1"}
	bar.Open.Source = *value(t, "2", model.UnitCurrency, model.CurrencyCNY)
	quote := flow.DailyBlockQuote(bar, flow.ReferenceOpen, "my-daily", b.Published, security.NoHalt)
	ref.Target = flow.PremiumBase{Date: bar.Date, Kind: flow.ReferenceOpen}
	ref.Quote = &quote
	b.Price = value(t, "1.99999999", model.UnitCurrency, model.CurrencyCNY)
	got := flow.CalculatePremium(b, ref, q.AsOf)
	if got.Status != flow.PremiumReady || got.Quote.Version != "v1" || got.Rate.String() != "-0.00000001" {
		t.Fatal("负半分位应远离零")
	}
	b.Price = value(t, "2.00000001", model.UnitCurrency, model.CurrencyCNY)
	got = flow.CalculatePremium(b, ref, q.AsOf)
	if got.Rate.String() != "0.00000001" {
		t.Fatal("正半分位应远离零")
	}
	b.Price = value(t, "2", model.UnitCurrency, model.CurrencyCNY)
	expect(t, flow.CalculatePremium(b, ref, q.AsOf).Rate, 0)
}

func TestBlockIdentityBridge(t *testing.T) {
	q, numbered, _ := blocks(t)
	located, both := numbered, numbered
	located.TradeID, located.Evidence = "", "notice-r3"
	both.Evidence = located.Evidence
	for _, rows := range [][]flow.BlockInput{{numbered, located, both}, {both, located, numbered}} {
		out, err := flow.QueryBlocks(context.Background(), blockClient(t, true, rows...), blockSelection, q)
		if err != nil || len(out.Result.Records) != 1 || len(out.Duplicates) != 2 || out.Totals[0].Count != 1 ||
			out.Result.Records[0].Value.Raw.TradeID != numbered.TradeID || out.Result.Records[0].Value.Raw.Evidence != located.Evidence {
			t.Fatal("同一原始位置与成交号的关联应与分页次序无关")
		}
	}
	wrong := both
	wrong.TradeID = "OTHER"
	out, err := flow.QueryBlocks(context.Background(), blockClient(t, true, numbered, located, both, wrong), blockSelection, q)
	if !errors.Is(err, flow.ErrBlockConflict) || len(out.Conflicts) != 1 || len(out.Totals) != 0 {
		t.Fatal("同一原始位置有多个成交号时无法确认笔数")
	}
}
