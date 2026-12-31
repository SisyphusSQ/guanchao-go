package flow_test

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var marginSelection = guanchao.Selection{Source: "synthetic-margin", Method: model.MethodCustom}

func marginSample(t *testing.T, venue model.Venue) (flow.MarginQuery, flow.MarginSeries) {
	t.Helper()
	q := flow.MarginQuery{Venue: venue, Date: "2024-01-31", AsOf: time.Date(2024, 2, 2, 0, 0, 0, 0, time.UTC)}
	id := model.InstrumentID{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Code: "DEMO"}
	row := flow.MarginInput{Venue: venue, Date: q.Date, Published: model.Publication{Day: "2024-02-01", Zone: "Asia/Shanghai"},
		Scope: flow.MarginScope{Code: "sample", Currency: model.CurrencyCNY}, ID: &id, Membership: flow.MarginActive, BalanceScope: flow.CurrentBalances,
		Fields: map[flow.MarginField]model.Value{
			flow.FinancingBalance: *amount(t, "0.7"), flow.FinancingBought: *amount(t, "0.02"),
			flow.FinancingRepaid:  *amount(t, "0.03"),
			flow.LendingRemaining: *value(t, "0.02", model.UnitTenThousandShares, ""),
			flow.LendingSold:      *value(t, "150", model.UnitShare, ""), flow.LendingRepaid: *value(t, "0", model.UnitShare, ""),
		}}
	official := row
	official.Membership, official.ID = "", nil
	official.Fields = maps.Clone(row.Fields)
	official.Fields[flow.LendingBalance] = *amount(t, "0.8")
	official.Fields[flow.FinancingBalance] = *value(t, "7000", model.UnitCurrency, model.CurrencyCNY)
	official.Fields[flow.LendingRemaining] = *value(t, "200", model.UnitShare, "")
	return q, flow.MarginSeries{Venue: venue, Date: q.Date, Details: []flow.MarginInput{row}, Totals: []flow.MarginInput{official}, DetailsComplete: true, TotalsComplete: true}
}

func marginClient(t *testing.T, sets ...flow.MarginSeries) *guanchao.Client {
	t.Helper()
	c := guanchao.NewClient()
	s, err := flow.NewMarginSource(marginSelection.Source, 1, sets...)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Register(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func compare(t *testing.T, a flow.MarginAudit, f flow.MarginField, u model.Unit) flow.MarginComparison {
	t.Helper()
	for _, c := range a.Comparisons {
		if c.Field == f && c.Unit == u {
			return c
		}
	}
	t.Fatalf("漏字段 %s %s", f, u)
	return flow.MarginComparison{}
}

func TestMarginFieldsAndMarketCoverage(t *testing.T) {
	q, sh := marginSample(t, model.VenueXSHG)
	_, sz := marginSample(t, model.VenueXSHE)
	sz.Totals, sz.TotalsComplete = nil, false
	sh.Details = append(sh.Details, sh.Details[0])
	c := marginClient(t, sh, sz)
	delete(sh.Details[0].Fields, flow.FinancingRepaid)
	q.Venue = ""
	got, err := flow.QueryMargin(context.Background(), c, marginSelection, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrUnsupported) ||
		got.Completeness != model.Partial || len(got.Markets) != 3 || got.Markets[0].Completeness != model.Complete ||
		got.Markets[1].Completeness != model.Partial || got.Markets[2].Completeness != model.NotCovered {
		t.Fatalf("场所状态 %v", err)
	}
	m := got.Markets[0]
	a := m.Audits[0]
	if len(m.Details.Duplicates) != 1 || len(a.Active) != 1 || len(got.Markets[1].Details.Result.Records) != 1 {
		t.Fatal("跨页重复或单市场明细丢失")
	}
	for _, tc := range []struct {
		f    flow.MarginField
		u    model.Unit
		want int64
	}{
		{flow.FinancingBought, model.UnitCurrency, 200}, {flow.FinancingRepaid, model.UnitCurrency, 300},
		{flow.FinancingBalance, model.UnitCurrency, 7000}, {flow.LendingRepaid, model.UnitShare, 0},
		{flow.LendingRemaining, model.UnitShare, 200}, {flow.LendingSold, model.UnitShare, 150},
	} {
		item := compare(t, a, tc.f, tc.u)
		expect(t, item.Detail.Known, tc.want)
		expect(t, item.Difference, 0)
		if !item.Comparable || item.Participating != 1 {
			t.Fatal(tc.f)
		}
	}
	money := compare(t, a, flow.LendingBalance, model.UnitCurrency)
	if money.Detail.Known != nil || money.Detail.Missing != 1 || money.Comparable || money.Difference != nil {
		t.Fatal("未报金额不能补齐")
	}
	expect(t, money.Reported.Normalized.Number, 8000)
	q.ID = sz.Details[0].ID
	single, err := flow.QueryMargin(context.Background(), c, marginSelection, q)
	if err != nil || len(single.Markets) != 1 || single.Markets[0].Official != nil || len(single.Markets[0].Details.Result.Records) != 1 {
		t.Fatal("单票不能与整市比较")
	}
}

func TestMarginBalanceUniverse(t *testing.T) {
	q, set := marginSample(t, model.VenueBJSE)
	removed := set.Details[0]
	old := *removed.ID
	old.Code = "REMOVED"
	removed.ID, removed.Membership = &old, flow.MarginRemoved
	set.Details = append(set.Details, removed)
	set.Totals[0].BalanceScope = flow.IncludingRemoved
	set.Totals[0].Fields[flow.FinancingBalance] = *amount(t, "1.4")
	for _, scope := range []flow.MarginBalanceScope{flow.CurrentBalances, flow.IncludingRemoved, ""} {
		for i := range set.Details {
			set.Details[i].BalanceScope = scope
		}
		got, err := flow.QueryMargin(context.Background(), marginClient(t, set), marginSelection, q)
		if err != nil {
			t.Fatal(err)
		}
		a := got.Markets[0].Audits[0]
		balance := compare(t, a, flow.FinancingBalance, model.UnitCurrency)
		bought := compare(t, a, flow.FinancingBought, model.UnitCurrency)
		if len(a.Removed) != 1 || len(a.Active) != 1 || !bought.Comparable || bought.Participating != 1 {
			t.Fatal("余额范围不影响当日买入")
		}
		if scope == flow.IncludingRemoved {
			expect(t, balance.Difference, 0)
			if !balance.Comparable || balance.Participating != 2 {
				t.Fatal("两边均含调出证券余额时应可比")
			}
		} else {
			expect(t, balance.Difference, 7000)
			if balance.Comparable {
				t.Fatal("余额口径不同不能判断完整可比")
			}
		}
	}
}

func TestMarginMixedUnitsAndOmissions(t *testing.T) {
	q, set := marginSample(t, model.VenueXSHE)
	etf := set.Details[0]
	id := *etf.ID
	id.Asset, id.Code = model.AssetETF, "DEMO-ETF"
	etf.ID = &id
	etf.Fields = map[flow.MarginField]model.Value{
		flow.LendingRemaining: *value(t, "0.03", model.UnitTenThousandFundShares, ""),
		flow.FinancingBought:  *value(t, "--", model.UnitCurrency, model.CurrencyCNY),
	}
	set.Details = append(set.Details, etf)
	set.Totals[0].OmittedAssets = []model.AssetClass{"bond"}
	got, err := flow.QueryMargin(context.Background(), marginClient(t, set), marginSelection, q)
	if err != nil {
		t.Fatal(err)
	}
	a := got.Markets[0].Audits[0]
	shares := compare(t, a, flow.LendingRemaining, model.UnitShare)
	fund := compare(t, a, flow.LendingRemaining, model.UnitFundShare)
	expect(t, shares.Detail.Known, 200)
	expect(t, fund.Detail.Known, 300)
	if shares.Comparable || fund.Reported != nil || fund.Difference != nil || compare(t, a, flow.FinancingBought, model.UnitCurrency).Detail.Missing != 1 {
		t.Fatal("混合品种或缺列不能对账为完整")
	}
	etf.Fields[flow.LendingRemaining] = *value(t, "300", model.UnitShare, "")
	got, err = flow.QueryMargin(context.Background(), marginClient(t, set), marginSelection, q)
	if !errors.Is(err, model.ErrUnitMismatch) || len(got.Markets[0].Details.Invalid) != 1 {
		t.Fatalf("ETF 份额不能当股数 %v", err)
	}
}

func TestMarginCorrectionsAndPublication(t *testing.T) {
	q, set := marginSample(t, model.VenueXSHG)
	update := set.Details[0]
	update.Revised = &model.Publication{Day: "2024-02-03", Zone: "Asia/Shanghai"}
	update.Backfill, update.Version = true, "v2"
	update.Fields = maps.Clone(update.Fields)
	update.Fields[flow.FinancingBalance] = *value(t, "0.00009", model.UnitHundredMillion, model.CurrencyCNY)
	delete(update.Fields, flow.FinancingBought)
	set.Details = []flow.MarginInput{update, set.Details[0]}
	ctx := context.Background()
	client := marginClient(t, set)
	out, err := flow.QueryMargin(ctx, client, marginSelection, q)
	if err != nil || len(out.Markets[0].Details.Previous) != 0 || len(out.Markets[0].Audits[0].Backfilled) != 0 {
		t.Fatal("回补不能提前出现")
	}
	expect(t, compare(t, out.Markets[0].Audits[0], flow.FinancingBalance, model.UnitCurrency).Detail.Known, 7000)
	q.AsOf = q.AsOf.Add(24 * time.Hour)
	out, err = flow.QueryMargin(ctx, client, marginSelection, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(out.Markets[0].Details.Result.Records) != 0 {
		t.Fatal("不能假定更正当天已知先后")
	}
	q.AsOf = q.AsOf.Add(24 * time.Hour)
	out, err = flow.QueryMargin(ctx, client, marginSelection, q)
	if err != nil || len(out.Markets[0].Details.Previous) != 1 || len(out.Markets[0].Audits[0].Backfilled) != 1 {
		t.Fatalf("更正后缺版本 %v", err)
	}
	a := out.Markets[0].Audits[0]
	expect(t, compare(t, a, flow.FinancingBalance, model.UnitCurrency).Difference, -2000)
	if compare(t, a, flow.FinancingBought, model.UnitCurrency).Detail.Known != nil {
		t.Fatal("新版本缺列不可沿用旧数")
	}
	other := update
	other.Version = "v3"
	set.Details = append(set.Details, other)
	out, err = flow.QueryMargin(ctx, marginClient(t, set), marginSelection, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(out.Markets[0].Details.Conflicts) != 1 {
		t.Fatalf("同日冲突不能任选 %v", err)
	}
}

func TestMarginPartialPagesAndScope(t *testing.T) {
	q, set := marginSample(t, model.VenueXSHE)
	set.Details = append(set.Details, set.Details[0])
	set.Totals[0].Scope.Code = "other"
	s, err := flow.NewMarginSource(marginSelection.Source, 1, set)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient(guanchao.WithPageLimit(1))
	if err := s.Register(c); err != nil {
		t.Fatal(err)
	}
	out, err := flow.QueryMargin(context.Background(), c, marginSelection, q)
	if !errors.Is(err, guanchao.ErrPageLimit) || !errors.Is(err, flow.ErrMarginScope) || out.Completeness != model.Partial || len(out.Markets[0].Audits) != 2 {
		t.Fatalf("分表口径不同且明细截断 %v", err)
	}
	for _, a := range out.Markets[0].Audits {
		if compare(t, a, flow.FinancingBalance, model.UnitCurrency).Difference != nil {
			t.Fatal("不能跨表计算差额")
		}
	}
}

func TestMarginDelayedAndExcluded(t *testing.T) {
	q, set := marginSample(t, model.VenueXSHE)
	first := set.Details[0]
	late := first
	id := *first.ID
	id.Code = "LATE"
	late.ID = &id
	late.Published.Day = "2024-02-05"
	late.Membership = flow.MarginExcluded
	set.Details = append(set.Details, late)
	client := marginClient(t, set)
	out, err := flow.QueryMargin(context.Background(), client, marginSelection, q)
	if !errors.Is(err, flow.ErrMarginCoverage) || len(out.Markets[0].Details.Result.Records) != 1 || out.Completeness != model.Partial {
		t.Fatalf("缺少尚未公开的明细，不能声明完整 %v", err)
	}
	q.AsOf = q.AsOf.Add(4 * 24 * time.Hour)
	out, err = flow.QueryMargin(context.Background(), client, marginSelection, q)
	if err != nil {
		t.Fatal(err)
	}
	audit := out.Markets[0].Audits[0]
	if len(audit.Excluded) != 1 || len(audit.Active) != 1 || compare(t, audit, flow.FinancingBought, model.UnitCurrency).Comparable {
		t.Fatal("明确排除的标的不应参加完整对账")
	}
}

type limitedMargin struct {
	count int
	err   error
}

func (p *limitedMargin) FetchPage(_ context.Context, _ flow.MarginRequest, _ string) (guanchao.Page[flow.MarginInput], error) {
	p.count++
	return guanchao.Page[flow.MarginInput]{}, p.err
}

func TestMarginStopsOnAccessFailure(t *testing.T) {
	for _, reason := range []error{model.ErrRateLimited, model.ErrUnauthorized, model.ErrQuota} {
		c := guanchao.NewClient()
		p := &limitedMargin{err: reason}
		scopes := []guanchao.Scope{{Market: "CN", Venue: "XSHG", Granularity: "day"}, {Market: "CN", Venue: "XSHE", Granularity: "day"}}
		for _, ep := range []*guanchao.Endpoint[flow.MarginRequest, flow.MarginInput]{flow.MarginDetailEndpoint(), flow.MarginTotalEndpoint()} {
			if err := guanchao.Register(c, ep, marginSelection.Source, marginSelection.Method, scopes, p); err != nil {
				t.Fatal(err)
			}
		}
		q, _ := marginSample(t, "XSHG")
		q.Venue = ""
		r, err := flow.QueryMargin(t.Context(), c, marginSelection, q)
		if !errors.Is(err, reason) || p.count != 1 || len(r.Markets) != 1 || r.Markets[0].Official != nil {
			t.Fatal(err, p.count, r)
		}
	}
}

func TestMarginServerSelection(t *testing.T) {
	q, set := marginSample(t, "XSHG")
	src, err := flow.NewMarginSource(marginSelection.Source, 2, set)
	if err != nil {
		t.Fatal(err)
	}
	env := guanchao.Server | guanchao.Scheduled
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err = src.RegisterFor(c, env); err != nil {
		t.Fatal(err)
	}
	r, err := flow.QueryMargin(t.Context(), c, marginSelection, q)
	if err != nil || len(r.Markets) != 1 || len(r.Markets[0].Audits) != 1 {
		t.Fatal(r, err)
	}
}
