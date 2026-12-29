package derivative

import (
	"math"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// 对现货取 q 为连续股息率，对期货取 q=r。a、b 是折现后的远期价格和行权价。
// 只有估值模型使用浮点超越函数，合约、报价和原参数仍保留原十进制。
type blackParams struct {
	model                   PricingModel
	sign, spot, years, root float64
	rate, yield, discount   float64
	a, b, logMoneyness      float64
	lower, upper            float64
}

func finiteNumber(x float64) bool {
	return !math.IsInf(x, 0) && !math.IsNaN(x)
}

func newBlackParams(kind PricingModel, side OptionRight, spot, strike model.Decimal, years, rate, yield float64) (blackParams, error) {
	s, _ := spot.Rat().Float64()
	k, _ := strike.Rat().Float64()
	if s == k && spot.Cmp(strike) != 0 {
		return blackParams{}, ErrPricingPrecision
	}
	p := blackParams{model: kind, sign: 1, spot: s, years: years, root: math.Sqrt(years), rate: rate, yield: yield}
	p.discount = math.Exp(-yield * years)
	p.a, p.b = s*p.discount, k*math.Exp(-rate*years)
	if !(p.a > 0 && p.b > 0) || !finiteNumber(p.a) || !finiteNumber(p.b) {
		return blackParams{}, ErrPricingPrecision
	}
	if math.Abs(s-k) < k/2 {
		p.logMoneyness = math.Log1p((s - k) / k)
	} else {
		p.logMoneyness = math.Log(s / k)
	}
	p.logMoneyness += (rate - yield) * years
	p.upper = p.a
	if side == Put {
		p.sign, p.upper = -1, p.b
	}
	p.lower = max(p.sign*(p.a-p.b), 0)
	if p.lower >= p.upper {
		return blackParams{}, ErrPricingPrecision
	}
	return p, nil
}

// 用互补误差函数直接算小尾概率，避免从 1 中扣掉接近 1 的累计概率。
func normalCDF(x float64) float64 { return math.Erfc(-x/math.Sqrt2) / 2 }

// 只求虚值侧的时间价值，实值侧利用看涨看跌平价还原。远期平值时用 erf
// 直接计算差值，避免很短期限下两个接近 0.5 的数相减。
func (p blackParams) price(sigma float64) (value, d1 float64) {
	w := sigma * p.root
	if p.a == p.b {
		return p.a * math.Erf(w/(2*math.Sqrt2)), w / 2
	}
	m := p.logMoneyness / w
	d1, d2 := m+w/2, m-w/2
	if p.a < p.b {
		return p.lower + (p.a*normalCDF(d1) - p.b*normalCDF(d2)), d1
	}
	return p.lower + (p.b*normalCDF(-d2) - p.a*normalCDF(-d1)), d1
}

func (p blackParams) risk(sigma float64) (*ModelRisk, error) {
	price, d1 := p.price(sigma)
	if !(price > p.lower && price < p.upper) {
		return nil, ErrPricingPrecision
	}
	density := math.Exp(-d1*d1/2) / math.Sqrt(2*math.Pi)
	v := &ModelRisk{Model: p.model, DayCount: "ACT/365F", Years: p.years, Rate: p.rate,
		Volatility: sigma, TheoreticalPrice: price}
	if p.model == BlackScholesMerton {
		v.DividendYield = &p.yield
	}
	v.Delta = p.sign * p.discount * normalCDF(p.sign*d1)
	v.Gamma = p.discount * density / (p.spot * sigma * p.root)
	v.Vega = p.a * density * p.root / 100
	v.Theta = (-p.a*density*sigma/(2*p.root) + p.rate*price + (p.yield-p.rate)*p.spot*v.Delta) / 365
	if v.Delta == 0 || v.Gamma <= 0 || v.Vega <= 0 ||
		!finiteNumber(v.Delta) || !finiteNumber(v.Gamma) || !finiteNumber(v.Vega) || !finiteNumber(v.Theta) {
		return nil, ErrPricingPrecision
	}
	return v, nil
}
