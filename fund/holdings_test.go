package fund_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func amount(t *testing.T, text string, unit model.Unit, currency model.Currency) model.Value {
	t.Helper()
	v, err := model.ParseValue(text, unit, currency, "--")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func portfolio(t *testing.T) fund.HoldingReport {
	t.Helper()
	r := fund.HoldingReport{Market: "CN", Product: "P", Covers: []fund.ShareID{"A", "C"}, Kind: fund.Quarterly,
		Period: dates("2024-01-01", "2024-03-31"), Version: "first", Published: release("2024-04-18"),
		Scope: fund.TopTen, RowsComplete: true}
	ids := map[fund.HoldingCode]model.InstrumentID{}
	for i, tc := range []struct {
		label    string
		market   model.Market
		venue    model.Venue
		currency model.Currency
	}{
		{"沪", "CN", "XSHG", "CNY"}, {"港", "HK", "XHKG", "HKD"}, {"美", "US", "XNAS", "USD"},
	} {
		code := fund.HoldingCode{Market: tc.label, Code: "0077"}
		ids[code] = model.InstrumentID{Market: tc.market, Venue: tc.venue, Asset: model.AssetStock, Code: code.Code}
		r.Positions = append(r.Positions, fund.Holding{Rank: 3 - i, Raw: code, Quantity: amount(t, "21.00", model.UnitShare, ""),
			MarketValue: amount(t, "1024.09", model.UnitCurrency, tc.currency), Weight: amount(t, "1.15%", model.UnitPercent, "")})
	}
	mapped, err := r.WithMappings(ids)
	if err != nil {
		t.Fatal(err)
	}
	return mapped
}

func holdingQuery(r fund.HoldingReport) fund.HoldingQuery {
	return fund.HoldingQuery{Market: r.Market, Product: r.Product, Level: fund.ProductLevel, Shares: []fund.ShareID{"A", "C", "C"},
		Kind: r.Kind, Period: r.Period, AsOf: time.Date(2024, 4, 19, 0, 0, 0, 0, time.UTC)}
}

func TestHoldingVisibilityAndMarkets(t *testing.T) {
	ctx := context.Background()
	first := portfolio(t)
	revised := portfolio(t)
	revision, err := model.ParseInstant("2024-04-22T11:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	revised.Revised = &model.Publication{At: &revision}
	revised.Version = "second"
	revised.Positions[0].Weight = amount(t, "0.0116", model.UnitRatio, "")
	h, err := fund.NewHoldings("forms", []fund.HoldingReport{revised, first, first})
	if err != nil {
		t.Fatal(err)
	}
	*first.Positions[0].Weight.Number = model.DecimalFromInt(1)
	client := guanchao.NewClient()
	if err := h.Register(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "forms", Method: model.MethodCustom}
	q := holdingQuery(first)
	for _, tc := range []struct {
		cutoff         time.Time
		cause          error
		version, value string
	}{
		{time.Date(2024, 3, 31, 11, 0, 0, 0, time.UTC), model.ErrNotCovered, "", ""},
		{time.Date(2024, 4, 18, 0, 0, 0, 0, time.UTC), model.ErrTimeUncertain, "", ""},
		{q.AsOf, model.ErrPartial, "first", "1.15"},
		{revision.Time().Add(-time.Second), model.ErrPartial, "first", "1.15"},
		{revision.Time(), model.ErrPartial, "second", "0.0116"},
		{q.AsOf, model.ErrPartial, "first", "1.15"},
	} {
		q.AsOf = tc.cutoff
		result, err := guanchao.Query(ctx, client, fund.HoldingsEndpoint(), sel, q)
		if !errors.Is(err, tc.cause) {
			t.Fatalf("披露时点: %v", err)
		}
		if tc.version == "" {
			if len(result.Records) != 0 || result.Empty() {
				t.Fatal("没有可见报告不能理解为已清仓")
			}
			continue
		}
		if len(result.Records) != 1 || result.Failures[0].Object != "report.1.scope.top_ten" {
			t.Fatal("多个份额共享一份节选")
		}
		report := result.Records[0].Value
		if report.Version != tc.version || report.Scope != fund.TopTen || report.Effective != q.Period.End || len(report.Positions) != 3 || report.Positions[0].Weight.Number.String() != tc.value {
			t.Fatal("修订、排名或时点错误")
		}
		for i, currency := range []model.Currency{"CNY", "HKD", "USD"} {
			item := report.Positions[i]
			if item.Rank != 3-i || item.Instrument.Market != []model.Market{"CN", "HK", "US"}[i] || item.Raw.Code != "0077" ||
				item.MarketValue.Currency != currency || item.MarketValue.Number.String() != "1024.09" || item.Quantity.Number.String() != "21.00" {
				t.Fatalf("原始字段 %d 错误", i)
			}
		}
		*report.Positions[0].Weight.Number = model.DecimalFromInt(3)
		report.Positions[0].Instrument.Market = "ZZ"
	}
}

func TestHoldingScopesAndUnknown(t *testing.T) {
	ctx := context.Background()
	product := portfolio(t)
	product.Scope = fund.FullPortfolio
	share := portfolio(t)
	share.Share, share.Covers = "A", nil
	share.Scope, share.Description = fund.OtherDisclosure, "自选行业明细"
	share.Positions[0].Instrument = nil
	share.Positions[0].Raw.Market = ""
	share.Positions[1].Instrument = nil
	share.Positions[2].Weight = amount(t, "--", model.UnitPercent, "")
	share.RowsComplete = false
	h, err := fund.NewHoldings("forms", []fund.HoldingReport{product, share})
	if err != nil {
		t.Fatal(err)
	}
	q := holdingQuery(product)
	all, err := h.Lookup(ctx, q)
	if err != nil || all.Completeness != model.Complete || len(all.Records) != 1 || all.Records[0].Value.Share != "" {
		t.Fatalf("完整的产品组合: %v", err)
	}
	q.Level = fund.ShareLevel
	part, err := h.Lookup(ctx, q)
	if !errors.Is(err, model.ErrPartial) || len(part.Records) != 1 || part.Records[0].Value.Share != "A" {
		t.Fatalf("不能用产品组合补份额: %v", err)
	}
	if r := part.Records[0].Value.Positions[1]; r.Instrument != nil || r.Raw.Code != "0077" || r.Raw.Market != "港" {
		t.Fatal("未映射原码丢失")
	}
	want := map[string]bool{"report.1.scope.other": true, "report.1.rows": true, "request.2.report": true, "report.1.row.1.market": true, "report.1.row.2.mapping": true, "report.1.row.3.weight": true}
	for _, f := range part.Failures {
		delete(want, f.Object)
	}
	if len(want) != 0 {
		t.Fatalf("缺少定位: %v", want)
	}
	q.Level = fund.ProductLevel
	q.Shares = []fund.ShareID{"X"}
	if r, err := h.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) > 0 {
		t.Fatal("不能映射未确认份额")
	}
	q.Shares = nil
	q.Kind = fund.Annual
	if r, err := h.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) > 0 {
		t.Fatal("季报不能代替年报")
	}
}

func TestHoldingRevisionFirstInstant(t *testing.T) {
	first := portfolio(t)
	first.Scope = fund.FullPortfolio
	first.Published = navAt("2024-04-18T18:00:00+08:00")
	correction := first
	fixed := navAt("2024-04-22T11:45:00+08:00")
	correction.Version, correction.Revised = "second", &fixed
	q := holdingQuery(first)
	q.AsOf = fixed.At.Time()
	for _, tc := range []struct {
		raw      string
		conflict bool
	}{
		{"2024-04-18T10:00:00Z", false},
		{"2024-04-18T10:00:01Z", true},
	} {
		correction.Published = navAt(tc.raw)
		h, err := fund.NewHoldings("forms", []fund.HoldingReport{correction, first})
		if err != nil {
			t.Fatal(err)
		}
		r, err := h.Lookup(context.Background(), q)
		if tc.conflict {
			if !errors.Is(err, model.ErrVersionConflict) || len(r.Records) != 0 {
				t.Fatal("首发时间不一致", err)
			}
			continue
		}
		if err != nil || len(r.Records) != 1 || r.Records[0].Value.Version != correction.Version || r.Records[0].Value.Published.At.String() != tc.raw {
			t.Fatal(r, err)
		}
	}
}

func TestHoldingConflict(t *testing.T) {
	r, duplicate := portfolio(t), portfolio(t)
	duplicate.Positions[0].Quantity = amount(t, "10", model.UnitShare, "")
	h, err := fund.NewHoldings("forms", []fund.HoldingReport{r, duplicate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Lookup(context.Background(), holdingQuery(r)); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("同一版不能按输入顺序覆盖冲突")
	}
	if _, err := r.WithMappings(map[fund.HoldingCode]model.InstrumentID{r.Positions[0].Raw: *r.Positions[1].Instrument}); !errors.Is(err, model.ErrData) {
		t.Fatal("不允许覆盖已确认的市场映射")
	}
	r.Positions[0].Weight = r.Positions[0].Quantity
	if _, err := fund.NewHoldings("forms", []fund.HoldingReport{r}); !errors.Is(err, model.ErrData) {
		t.Fatal("份数不能表示权重")
	}
}

func TestSamePortfolioFromSeparateShares(t *testing.T) {
	first, second := portfolio(t), portfolio(t)
	first.Covers, second.Covers = []fund.ShareID{"A"}, []fund.ShareID{"C"}
	h, err := fund.NewHoldings("forms", []fund.HoldingReport{first, second})
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.Lookup(context.Background(), holdingQuery(first))
	if !errors.Is(err, model.ErrPartial) || len(got.Records) != 1 || len(got.Records[0].Value.Covers) != 2 || len(got.Failures) != 1 {
		t.Fatalf("份额入口重复取得同一张表: %v", err)
	}
}
