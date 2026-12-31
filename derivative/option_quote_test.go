package derivative_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestOptionRiskSources(t *testing.T) {
	ctx := context.Background()
	f := optionSample(t, model.VenueCFFEX)
	f.add(t, "C", derivative.Call, "4000", derivative.StandardSeries, "2024-06-21")
	f.add(t, "P", derivative.Put, "4000", derivative.StandardSeries, "2024-06-21")
	f.data.Quotes[0].Reported = &derivative.ReportedRisk{
		Model:            "custom",
		TheoreticalPrice: derivative.ReportedMeasure{Number: testNumber(12), Unit: "指数点"},
		IV:               derivative.ReportedMeasure{Number: testNumber(31), Unit: "%"},
		Delta:            derivative.ReportedMeasure{Number: testNumber(0)},
		Gamma:            derivative.ReportedMeasure{Number: testNumber(2), Unit: "每点"},
		Theta:            derivative.ReportedMeasure{Number: testNumber(-1), Unit: "每交易日"},
		Vega:             derivative.ReportedMeasure{Number: testNumber(3), Unit: "每单位波动率"},
	}
	f.data.Dailies[0].Reported = &derivative.ReportedRisk{IV: derivative.ReportedMeasure{Number: testNumber(32), Unit: "%"}}
	b := f.options(t)
	*f.data.Quotes[0].Reported.IV.Number = model.DecimalFromInt(100)
	*f.data.Dailies[0].Reported.IV.Number = model.DecimalFromInt(200)
	chain, err := b.Chain(ctx, f.q)
	if err != nil || len(chain.Records) != 1 {
		t.Fatal(chain, err)
	}
	row := chain.Records[0].Value
	if row.Put.Quote.Reported != nil || row.Put.Daily.Reported != nil {
		t.Fatal("缺失的风险字段不从价格或另一侧反推")
	}
	check := func(leg *derivative.OptionLeg) {
		t.Helper()
		quote, daily := leg.Quote.Reported, leg.Daily.Reported
		if quote == nil || daily == nil || quote.IV.Number.String() != "31" || quote.IV.Unit != "%" ||
			daily.IV.Number.String() != "32" || daily.IV.Unit != "%" || daily.Delta.Number != nil || daily.Model != "" ||
			leg.Quote.At.String() != "2024-06-17T10:00:00.123+08:00" || leg.Daily.Published.At.String() != "2024-06-17T16:00:00+08:00" {
			t.Fatal("快照与日表的数值和时点需独立", quote, daily)
		}
		if quote.Model != "custom" || quote.TheoreticalPrice.Number.String() != "12" || quote.TheoreticalPrice.Unit != "指数点" ||
			quote.Delta.Number == nil || quote.Delta.Number.Sign() != 0 || quote.Delta.Unit != "" ||
			quote.Gamma.Unit != "每点" || quote.Theta.Unit != "每交易日" || quote.Vega.Unit != "每单位波动率" {
			t.Fatal("原报零、未知单位及模型不能更改", quote)
		}
	}
	check(row.Call)
	*row.Call.Quote.Reported.IV.Number = model.DecimalFromInt(300)
	*row.Call.Daily.Reported.IV.Number = model.DecimalFromInt(400)
	single, err := b.Contract(ctx, f.single())
	if err != nil || len(single.Records) != 1 {
		t.Fatal(single, err)
	}
	check(&single.Records[0].Value)
}

func TestOptionQuoteVisibility(t *testing.T) {
	ctx := context.Background()
	f := optionSample(t, model.VenueCFFEX)
	f.add(t, "C", derivative.Call, "4000", derivative.StandardSeries, "2024-06-21")
	first := f.data.Quotes[0]
	revised := first
	revised.Last, revised.Available = testNumber(7), instant(t, "2024-06-17T10:03:00+08:00")
	late := first
	late.At, late.Available = instant(t, "2024-06-17T09:58:00+08:00"), instant(t, "2024-06-17T10:06:00+08:00")
	late.Last = testNumber(1)
	f.data.Quotes = []derivative.OptionQuote{late, revised, first}
	after := instant(t, "2024-06-18T01:00:00Z")
	correction := f.data.Dailies[0]
	correction.Settlement, correction.Published = testNumber(8), model.Publication{At: &after}
	f.data.Dailies = append(f.data.Dailies, correction)
	q := f.single()
	q.RequireSettlement = true
	b := f.options(t)
	for _, tc := range []struct{ at, price, settlement string }{
		{"2024-06-17T10:00:45+08:00", "", ""},
		{"2024-06-17T10:02:00+08:00", "3", ""},
		{"2024-06-17T10:03:00+08:00", "7", ""},
		{"2024-06-17T17:00:00+08:00", "7", "6"},
		{"2024-06-18T09:00:00+08:00", "7", "8"},
	} {
		q.AsOf = instant(t, tc.at).Time()
		got, err := b.Contract(ctx, q)
		if len(got.Records) != 1 || errors.Is(err, derivative.ErrOptionQuote) != (tc.price == "") ||
			errors.Is(err, derivative.ErrSettlementMissing) != (tc.settlement == "") || tc.settlement != "" && err != nil {
			t.Fatal(tc, got, err)
		}
		v := got.Records[0].Value
		if (v.Quote == nil) != (tc.price == "") || v.Quote != nil && v.Quote.Last.String() != tc.price ||
			(v.Daily == nil) != (tc.settlement == "") || v.Daily != nil && v.Daily.Settlement.String() != tc.settlement {
			t.Fatal("报价修订和收市日表必须各自截至指定时刻", tc, v)
		}
	}
	conflict := revised
	conflict.Last = testNumber(10)
	f.data.Quotes = append(f.data.Quotes, conflict)
	if got, err := f.options(t).Contract(ctx, q); !errors.Is(err, model.ErrVersionConflict) || got.Records[0].Value.Quote != nil || got.Records[0].Value.Daily == nil {
		t.Fatal("同一时刻的冲突报价不能按输入顺序裁决", got, err)
	}
}

func TestOptionTargetAndAdjustment(t *testing.T) {
	ctx := context.Background()
	f := optionSample(t, model.VenueXSHG)
	f.add(t, "C", derivative.Call, "2.435", "A", "2024-06-26")
	current := f.catalog.Rules[0]
	current.Valid.Start, current.Version = "2024-06-17", "adjusted"
	previous := current
	previous.Valid, previous.Version = model.DateRange{Start: "2024-06-01", End: "2024-06-16"}, "original"
	previous.Multiplier = model.DecimalFromInt(10000)
	op := *current.Option
	op.Adjustment, op.TradingCode, op.Strike = derivative.StandardSeries, "C-original", optionNumber(t, "2.500")
	previous.Option = &op
	f.catalog.Rules = []derivative.Rule{current, previous}
	query := query(t, f.catalog.Contracts[0])
	query.Code, query.Date = "C", "2024-06-14"
	c := catalog(t, f.catalog)
	before, err := c.Resolve(ctx, query)
	if err != nil || before.Rule.Option.Adjustment != derivative.StandardSeries || before.Rule.Option.Strike.String() != "2.500" ||
		before.Rule.Multiplier.String() != "10000" {
		t.Fatal("原合约条件被后来的调整覆盖", before, err)
	}
	f.data.Quotes[0].RuleVersion = previous.Version
	f.data.Dailies[0].RuleVersion = current.Version
	got, err := f.options(t).Contract(ctx, f.single())
	if !errors.Is(err, derivative.ErrOptionTerms) || !errors.Is(err, model.ErrPartial) {
		t.Fatal(got, err)
	}
	v := got.Records[0].Value
	if v.Spec.Rule.Option.TradingCode != "C-A" || v.Spec.Rule.Multiplier.String() != "10265" || v.Quote != nil || v.Daily == nil {
		t.Fatal("不允许调整前的报价匹配新交割物", v)
	}
	other := f.q.Target.ETF.Instrument
	other.Code = "510300"
	f.catalog.Contracts[0].Underlying = &other
	if _, err := derivative.NewCatalog("my-catalog", f.catalog); !errors.Is(err, derivative.ErrOptionTarget) {
		t.Fatal("标的代码相互矛盾", err)
	}
}

func TestOptionMismatch(t *testing.T) {
	ctx := context.Background()
	f := optionSample(t, model.VenueSHFE)
	f.add(t, "C", derivative.Call, "70000", derivative.StandardSeries, "2024-06-24")
	f.add(t, "P", derivative.Put, "70000", derivative.StandardSeries, "2024-06-24")
	other := *f.q.Target.Future
	other.Month = "2034-07"
	f.catalog.Rules[1].Option.Target.Future = &other
	if got, err := f.options(t).Chain(ctx, f.q); !errors.Is(err, derivative.ErrOptionSide) || got.Records[0].Value.Put != nil {
		t.Fatal("同码异月的标的期货不能配对", got, err)
	}
	f.catalog.Rules[1].Option.Target = f.q.Target
	f.catalog.Rules[1].Multiplier = model.DecimalFromInt(10)
	if got, err := f.options(t).Chain(ctx, f.q); !errors.Is(err, derivative.ErrOptionTerms) || len(got.Records) != 0 {
		t.Fatal("交割物不一致", got, err)
	}
	f.catalog.Rules[1].Multiplier = model.DecimalFromInt(5)
	f.add(t, "C2", derivative.Call, "70000.0", derivative.StandardSeries, "2024-06-24")
	if got, err := f.options(t).Chain(ctx, f.q); !errors.Is(err, model.ErrVersionConflict) || got.Records[0].Value.Call != nil || got.Records[0].Value.Put == nil {
		t.Fatal("同侧重复候选不能任取一张", got, err)
	}
	f.catalog.Rules[0].Option.Target.Future.ID.Venue = model.VenueDCE
	if _, err := derivative.NewCatalog("my-catalog", f.catalog); !errors.Is(err, derivative.ErrOptionTarget) {
		t.Fatal("不可跨市场绑定商品", err)
	}
}

func TestOptionEvidence(t *testing.T) {
	ctx := context.Background()
	f := optionSample(t, model.VenueSHFE)
	f.add(t, "C", derivative.Call, "70000", derivative.StandardSeries, "2024-06-24")
	quote, daily := &f.data.Quotes[0], &f.data.Dailies[0]
	quote.At, quote.Available = instant(t, "2024-06-14T21:00:00+08:00"), instant(t, "2024-06-14T21:01:00+08:00")
	d := &f.catalog.Schedules[0].Days[0]
	d.Sessions = append(d.Sessions, calendar.Session{Kind: derivative.Night, Period: span(t, "2024-06-14T21:00:00", "2024-06-15T01:00:00")})
	q := f.single()
	q.AsOf = instant(t, "2024-06-14T21:02:00+08:00").Time()
	if got, err := f.options(t).Contract(ctx, q); err != nil || got.Records[0].Value.TradingTime.TradingDay != q.Date || got.Records[0].Value.Daily != nil {
		t.Fatal("跨午夜的夜盘归实际交易日", got, err)
	}
	q.AsOf = f.q.AsOf
	pub := instant(t, "2024-06-17T11:00:00+08:00")
	daily.Published = model.Publication{At: &pub}
	quote.Totals.VolumeBasis = ""
	if got, err := f.options(t).Contract(ctx, q); !errors.Is(err, derivative.ErrCountingMissing) || !errors.Is(err, model.ErrInvalidTime) ||
		got.Records[0].Value.Daily != nil || got.Records[0].Value.Quote == nil {
		t.Fatal("收市前不得使用当日结算，未注明统计口径应提示", got, err)
	}
	quote.Totals.VolumeBasis = derivative.SingleSided
	quote.Totals.OpenInterest = optionValue(t, "1", model.UnitContract, "")
	quote.Totals.PositionBasis = derivative.DoubleSided
	daily.Published = model.Publication{Day: f.q.Date, Zone: "Asia/Shanghai"}
	if got, err := f.options(t).Contract(ctx, q); !errors.Is(err, model.ErrUnitMismatch) || !errors.Is(err, model.ErrTimeUncertain) || got.Records[0].Value.Daily != nil {
		t.Fatal("不同持仓口径或公开时间不足", got, err)
	}
	quote.Totals.PositionBasis = derivative.SingleSided
	q.AsOf = instant(t, "2024-06-18T00:01:00+08:00").Time()
	f.data.Excerpt = true
	if got, err := f.options(t).Contract(ctx, q); !errors.Is(err, derivative.ErrReportExcerpt) || got.Completeness != model.Partial || got.Records[0].Value.Daily == nil {
		t.Fatal("明确摘录时不可宣称全量", got, err)
	}
	quote.Totals.Volume = optionValue(t, "1", model.UnitFundShare, "")
	if _, err := derivative.NewOptions("my-options", catalog(t, f.catalog), f.data); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal("成交合约量不能用标的份额", err)
	}
}

// 用自编权利金单价核对最小价位的整数倍数和每张或每手金额。单价不写入盘口或成交表。
func TestOptionPremiumUnits(t *testing.T) {
	for _, tc := range []struct {
		venue                                      model.Venue
		strike, priceUnit, multiplierUnit, premium string
		ticks, yuan                                int64
	}{
		{model.VenueXSHG, "2.600", "元/份", "份/张", "0.0473", 473, 473},
		{model.VenueCFFEX, "3800", "指数点", "元/点", "64.8", 324, 6480},
		{model.VenueSHFE, "67000", "元/吨", "吨/手", "726", 363, 3630},
	} {
		f := optionSample(t, tc.venue)
		f.add(t, "demo", derivative.Call, tc.strike, derivative.StandardSeries, "2024-06-26")
		got, err := f.options(t).Contract(context.Background(), f.single())
		if err != nil {
			t.Fatal(err)
		}
		v := got.Records[0].Value
		premium := optionNumber(t, tc.premium)
		ticks, err := premium.Quo(v.Spec.Rule.Tick, 0, model.RoundExact)
		if err != nil || ticks.Cmp(model.DecimalFromInt(tc.ticks)) != 0 {
			t.Fatal("权利金与最小变动价位之比不符", tc, ticks, err)
		}
		yuan, err := premium.Mul(v.Spec.Rule.Multiplier)
		if err != nil || v.Quote.PriceUnit != tc.priceUnit || v.Spec.Rule.MultiplierUnit != tc.multiplierUnit || yuan.Cmp(model.DecimalFromInt(tc.yuan)) != 0 {
			t.Fatal(tc, yuan, err)
		}
		f.data.Dailies[0].PriceUnit = "元/张"
		got, err = f.options(t).Contract(context.Background(), f.single())
		if !errors.Is(err, model.ErrUnitMismatch) || got.Records[0].Value.Daily != nil || got.Records[0].Value.Quote == nil {
			t.Fatal("错配的价格单位不可静默进入日结算", got, err)
		}
	}
}
