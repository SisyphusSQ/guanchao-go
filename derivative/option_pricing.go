package derivative

import (
	"errors"
	"fmt"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// ReportedMeasure 保留供应商原数和原单位。Number 为空表示缺数，Unit 为空表示来源未说明口径。
type ReportedMeasure struct {
	Number *model.Decimal
	Unit   string
}

// ReportedRisk 只存来源披露的模型与数值，时点和出处沿用所属报价或日表。
// Model 可留空，不把未知的参数、年化口径或敏感度单位推定为本地计算约定。
type ReportedRisk struct {
	Model            string
	TheoreticalPrice ReportedMeasure
	IV               ReportedMeasure
	Delta            ReportedMeasure
	Gamma            ReportedMeasure
	Theta            ReportedMeasure
	Vega             ReportedMeasure
}

func (r *ReportedRisk) clone() *ReportedRisk {
	if r == nil {
		return nil
	}
	v := *r
	for _, m := range []*ReportedMeasure{&v.TheoreticalPrice, &v.IV, &v.Delta, &v.Gamma, &v.Theta, &v.Vega} {
		m.Number = copyPointer(m.Number)
	}
	return &v
}

func (v OptionLeg) clone() OptionLeg {
	v.Spec.Contract = v.Spec.Contract.clone()
	if v.Spec.Rule != nil {
		r := v.Spec.Rule.clone()
		v.Spec.Rule = &r
	}
	if v.Quote != nil {
		q := v.Quote.clone()
		v.Quote = &q
	}
	if v.Daily != nil {
		d := v.Daily.clone()
		v.Daily = &d
	}
	v.TradingTime = copyPointer(v.TradingTime)
	v.Gaps = slices.Clone(v.Gaps)
	return v
}

// PricingModel 由调用方按标的和权利金结算方式选择，两个模型都只适用于欧式期权。
type PricingModel string

const (
	// BlackScholesMerton 使用 ETF 或指数现价和连续股息率。
	BlackScholesMerton PricingModel = "black-scholes-merton"
	// Black76 使用具体期货价格，假设预付权利金并贴现到估值时刻。
	Black76 PricingModel = "black-76"
)

// UnderlyingPrice 保存标的原始报价、发生和可用时刻以及可公开的来源记录编号。
// PriceUnit 必须和期权行权价单位一致。期货应给实际合约价。
type UnderlyingPrice struct {
	Target        OptionTarget
	Price         model.Decimal
	PriceUnit     string
	At, Available model.Instant
	Reference     string
}

// PricingInputs 是截至 OptionLeg.AsOf 的本地计算条件。ExpiryAt 为实际到期时刻，
// KnownAt 是这组参数全部已知的时刻。利率和连续股息率按连续复利年率给出。
// 波动率须为年化值。三个比率支持小数、百分数和基点。Volatility 和 Implied 必须二选一。
type PricingInputs struct {
	Model         PricingModel
	ExpiryAt      model.Instant
	KnownAt       model.Instant
	Underlying    *UnderlyingPrice
	Rate          *model.Value
	DividendYield *model.Value
	Volatility    *model.Value
	Implied       *IVRequest
}

func (p PricingInputs) clone() PricingInputs {
	if p.Underlying != nil {
		u := *p.Underlying
		u.Target = u.Target.clone()
		p.Underlying = &u
	}
	p.Rate, p.DividendYield = copyOptionValue(p.Rate), copyOptionValue(p.DividendYield)
	p.Volatility, p.Implied = copyOptionValue(p.Volatility), copyPointer(p.Implied)
	return p
}

// ModelRisk 是本地模型的近似解。价格与行权价同单位，未乘合约乘数。
// 年化利率、股息率与波动率是小数。Theta 为每自然日，Vega 为波动率每变动一个百分点。
// Delta、Gamma 对应所给标的的现价或期货价。Black76 的 DividendYield 为空。
type ModelRisk struct {
	Model            PricingModel
	DayCount         string
	Years            float64
	Rate             float64
	DividendYield    *float64
	Volatility       float64
	TheoreticalPrice float64
	Delta            float64
	Gamma            float64
	Theta            float64
	Vega             float64
}

// OptionValuation 保留合约、来源值和全部实际输入的独立副本。
// 只有成功时 Local 才有值。指定反解时 Solver 可提供已取得的边界和迭代信息。
type OptionValuation struct {
	Leg    OptionLeg
	Inputs PricingInputs
	Local  *ModelRisk
	Solver *IVStatus
}

var (
	// ErrPricingModel 表示行权方式、标的或定价假设不受支持。
	ErrPricingModel = fmt.Errorf("unsupported option pricing model: %w", model.ErrUnsupported)
	// ErrOptionExpired 表示已到达或超过明确给出的期权到期时刻。
	ErrOptionExpired = errors.New("option expired")
	// ErrUnderlyingPrice 表示缺少有效的标的报价或身份、单位不匹配。
	ErrUnderlyingPrice = errors.New("invalid option underlying price")
	// ErrPricingInput 表示合约证据、模型参数或实际可知时点不足。
	ErrPricingInput = fmt.Errorf("invalid option pricing inputs: %w", model.ErrInvalidRequest)
	// ErrPricingPrecision 表示浮点表示无法可靠区分时间价值、价格边界或敏感度。
	ErrPricingPrecision = errors.New("insufficient numerical precision for option pricing")
)

// EvaluateOption 用合约当时可见的证据计算理论价格和 Greeks。
// 传入 Implied 时先按指定原始价求解波动率，再用求得的同一个解计算各项结果。
// 失败时返回非空错误和保留原始输入的结果，不将供应商数值用作本地解。
func EvaluateOption(leg OptionLeg, in PricingInputs) (OptionValuation, error) {
	out := OptionValuation{Leg: leg.clone(), Inputs: in.clone()}
	params, err := pricingParams(leg, in)
	if err != nil {
		return out, err
	}
	var sigma float64
	if in.Implied != nil {
		sigma, out.Solver, err = params.implied(leg, *in.Implied)
	} else {
		sigma, err = annualRate(in.Volatility)
		if err == nil && sigma <= 0 {
			err = fmt.Errorf("%w: nonpositive volatility", ErrPricingInput)
		}
	}
	if err != nil {
		return out, err
	}
	out.Local, err = params.risk(sigma)
	return out, err
}
