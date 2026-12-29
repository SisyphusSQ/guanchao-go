package derivative_test

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/derivative"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func TestOptionRiskSources(t *testing.T) {
	leg, in := pricingFixture(t, pricingCases[0], derivative.Call)
	v, err := derivative.EvaluateOption(leg, in)
	if err != nil || v.Local.Delta == 0 || v.Local.TheoreticalPrice == 12 || v.Local.Volatility == .31 {
		t.Fatal("供应商值混入本地计算", v.Local, err)
	}
	*leg.Quote.Reported.IV.Number = model.DecimalFromInt(100)
	*leg.Daily.Reported.IV.Number = model.DecimalFromInt(200)
	*in.Volatility.Number = model.DecimalFromInt(0)
	in.Underlying.Target.ETF.Instrument.Code = "changed"
	if v.Leg.Quote.Reported.IV.Number.String() != "31" || v.Leg.Daily.Reported.IV.Number.String() != "32" ||
		v.Inputs.Volatility.Number.String() != "50" || v.Inputs.Underlying.Target.ETF.Instrument.Code != "510050" {
		t.Fatal("原始输入修改后污染已返回证据")
	}
	old := v.Leg.Quote.Reported
	if old.Model != "custom" || old.Delta.Number == nil || old.Delta.Number.Sign() != 0 || old.Gamma.Unit != "每点" ||
		old.Theta.Unit != "每交易日" || old.Vega.Unit != "每单位波动率" || old.IV.Unit != "%" ||
		v.Leg.Daily.Reported.Delta.Number != nil || v.Leg.Daily.Reported.Model != "" {
		t.Fatal("供应商披露的零、缺失、原单位和模型必须保持独立", old)
	}
	v.Leg.Quote, v.Leg.Daily = nil, nil
	if result, err := derivative.EvaluateOption(v.Leg, v.Inputs); err != nil || result.Local == nil {
		t.Fatal("固定波动率不应要求市场权利金", err)
	}
}

func TestOptionPricingFailures(t *testing.T) {
	for _, test := range []struct {
		name  string
		want  error
		alter func(*derivative.OptionLeg, *derivative.PricingInputs)
	}{
		{"到期瞬间", derivative.ErrOptionExpired, func(v *derivative.OptionLeg, p *derivative.PricingInputs) { v.AsOf = p.ExpiryAt.Time() }},
		{"超过到期", derivative.ErrOptionExpired, func(v *derivative.OptionLeg, p *derivative.PricingInputs) {
			v.AsOf = p.ExpiryAt.Time().Add(time.Second)
		}},
		{"到期日错配", model.ErrInvalidTime, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.ExpiryAt = p.KnownAt }},
		{"无报价", derivative.ErrUnderlyingPrice, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.Underlying = nil }},
		{"标的为零", derivative.ErrUnderlyingPrice, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.Underlying.Price = model.Decimal{} }},
		{"错误指数版本", derivative.ErrOptionTarget, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) {
			p.Underlying.Target.Index.Version = "other"
		}},
		{"标的单位错配", model.ErrUnitMismatch, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.Underlying.PriceUnit = "元/点" }},
		{"未来标的", model.ErrInvalidTime, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.Underlying.Available = p.ExpiryAt }},
		{"未来参数", model.ErrInvalidTime, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.KnownAt = p.ExpiryAt }},
		{"未来规格", model.ErrNotCovered, func(v *derivative.OptionLeg, p *derivative.PricingInputs) {
			v.Spec.Rule.Published = model.Publication{At: &p.ExpiryAt}
		}},
		{"未提供利率", derivative.ErrPricingInput, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.Rate = nil }},
		{"未提供股息率", derivative.ErrPricingInput, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.DividendYield = nil }},
		{"负波动率", derivative.ErrPricingInput, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.Volatility.Number = testNumber(-1) }},
		{"缺波动率", derivative.ErrPricingInput, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.Volatility = nil }},
		{"求解方式冲突", derivative.ErrPricingInput, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) {
			p.Implied = &derivative.IVRequest{Field: derivative.PremiumLast}
		}},
		{"股指误用期货", derivative.ErrPricingModel, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) { p.Model = derivative.Black76 }},
		{"美式", derivative.ErrPricingModel, func(v *derivative.OptionLeg, _ *derivative.PricingInputs) {
			v.Spec.Rule.Option.Style = derivative.American
		}},
		{"价格精度不足", derivative.ErrPricingPrecision, func(_ *derivative.OptionLeg, p *derivative.PricingInputs) {
			p.Underlying.Price = model.DecimalFromInt(1)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			leg, in := pricingFixture(t, pricingCases[1], derivative.Call)
			test.alter(&leg, &in)
			v, err := derivative.EvaluateOption(leg, in)
			if !errors.Is(err, test.want) || v.Local != nil || v.Leg.Quote.Reported.IV.Number.String() != "31" || v.Leg.Daily.Reported.IV.Number.String() != "32" {
				t.Fatal("失败必须保留来源而不回填本地结果", err, v.Local)
			}
		})
	}
	leg, in := pricingFixture(t, pricingCases[2], derivative.Put)
	in.DividendYield = optionValue(t, "0", model.UnitRatio, "")
	if _, err := derivative.EvaluateOption(leg, in); !errors.Is(err, derivative.ErrPricingInput) {
		t.Fatal("期货不重复输入股息率", err)
	}
	leg.Spec.Rule.Option.Style = derivative.American
	in.DividendYield = nil
	if v, err := derivative.EvaluateOption(leg, in); !errors.Is(err, derivative.ErrPricingModel) || v.Leg.Quote.Reported == nil || v.Local != nil {
		t.Fatal("美式期货期权禁用欧式公式", err)
	}
}

func TestOptionIVInputs(t *testing.T) {
	leg, in := pricingFixture(t, pricingCases[2], derivative.Put)
	in.Volatility = nil
	for _, tc := range []struct {
		field derivative.PremiumField
		want  string
	}{
		{derivative.PremiumLast, "6"}, {derivative.PremiumBid, "4"}, {derivative.PremiumAsk, "8"},
		{derivative.PremiumClose, "5"}, {derivative.PremiumSettlement, "6"},
	} {
		in.Implied = &derivative.IVRequest{Field: tc.field}
		v, err := derivative.EvaluateOption(leg, in)
		if err != nil || v.Solver.Premium.String() != tc.want || !v.Solver.Converged {
			t.Fatal(tc, v.Solver, err)
		}
	}
	in.Implied.Field = derivative.PremiumBid
	leg.Quote.Bids = leg.Quote.Bids[1:]
	if v, err := derivative.EvaluateOption(leg, in); !errors.Is(err, derivative.ErrPremiumMissing) || v.Local != nil {
		t.Fatal("缺买一不能借二档或其他价格", err)
	}
	in.Implied.Field = derivative.PremiumSettlement
	leg.Daily.Settlement = nil
	if v, err := derivative.EvaluateOption(leg, in); !errors.Is(err, derivative.ErrPremiumMissing) || v.Local != nil {
		t.Fatal("缺少结算不得回填收盘", err)
	}
	in.Implied.Field = derivative.PremiumClose
	leg.Daily.RuleVersion = "outdated"
	if _, err := derivative.EvaluateOption(leg, in); !errors.Is(err, derivative.ErrOptionTerms) {
		t.Fatal("错误结算规格", err)
	}
	in.Implied.Field = derivative.PremiumAsk
	leg.Quote.Available = in.ExpiryAt
	if _, err := derivative.EvaluateOption(leg, in); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal("未来报价", err)
	}
}

func TestOptionIVBounds(t *testing.T) {
	c := pricingCases[0]
	c.r = 0
	leg, in := pricingFixture(t, c, derivative.Call)
	in.Volatility, in.Implied = nil, &derivative.IVRequest{Field: derivative.PremiumLast}
	for _, target := range []int64{0, 4, 5, 100, 101} {
		leg.Quote.Last = testNumber(target)
		v, err := derivative.EvaluateOption(leg, in)
		if !errors.Is(err, derivative.ErrIVNoSolution) || v.Local != nil || v.Solver.Converged || v.Solver.Residual != nil ||
			v.Solver.Lower != 5 || v.Solver.Upper != 100 || v.Leg.Quote.Reported.IV.Number.String() != "31" {
			t.Fatal("不在开区间的价格不能给出有限正隐波", target, err, v.Solver)
		}
	}
	leg.Quote.Last = testNumber(10)
	in.Implied.MaxIterations = 1
	if v, err := derivative.EvaluateOption(leg, in); !errors.Is(err, derivative.ErrIVConvergence) || v.Local != nil ||
		v.Solver.Iterations != 1 || v.Solver.Converged || v.Solver.Residual == nil || v.Leg.Quote.Reported.Delta.Number == nil {
		t.Fatal("未收敛不返回末次试算值", err, v.Solver)
	}
}

func TestOptionIVResolution(t *testing.T) {
	c := pricingCases[0]
	c.strike, c.r, c.years = c.spot, 0, 1
	leg, in := pricingFixture(t, c, derivative.Call)
	in.Volatility, in.Implied = nil, &derivative.IVRequest{Field: derivative.PremiumLast}
	for _, text := range []string{"99.99999999999362", "99.999999999999999999"} {
		premium := optionNumber(t, text)
		leg.Quote.Last = &premium
		v, err := derivative.EvaluateOption(leg, in)
		if !errors.Is(err, derivative.ErrPricingPrecision) || v.Local != nil || v.Solver.Converged {
			t.Fatal("上界附近浮点价格已无法辨别相邻波动率，不能宣称收敛", text, err, v.Local, v.Solver)
		}
	}
}

func TestOptionIVWideAndShort(t *testing.T) {
	for _, tc := range []struct {
		sigma float64
		term  time.Duration
	}{
		{3.5, 365 * 24 * time.Hour}, {.2, time.Second},
	} {
		c := pricingCases[2]
		c.sigma, c.r, c.years = tc.sigma, -.01, tc.term.Hours()/(365*24)
		leg, in := pricingFixture(t, c, derivative.Put)
		given, err := derivative.EvaluateOption(leg, in)
		if err != nil {
			t.Fatal(err)
		}
		price := optionNumber(t, fmt.Sprintf("%.18f", given.Local.TheoreticalPrice))
		leg.Quote.Last = &price
		in.Volatility, in.Implied = nil, &derivative.IVRequest{Field: derivative.PremiumLast}
		solved, err := derivative.EvaluateOption(leg, in)
		if err != nil || math.Abs(solved.Local.Volatility-c.sigma) > 1e-9 {
			t.Fatal(tc, err, solved.Solver)
		}
	}
}
