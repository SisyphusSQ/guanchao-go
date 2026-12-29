package derivative_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/derivative"
	"github.com/SisyphusSQ/guanchao-go/model"
)

type pricingCase struct {
	venue                            model.Venue
	spot, strike, r, q, sigma, years float64
	call, put                        float64
}

// 参考价格来自 MathWorks 的 blsprice、blkprice 示例。时间、身份和原始字段自制。
var pricingCases = []pricingCase{
	{model.VenueXSHG, 100, 95, .1, 0, .5, .25, 13.6953, 6.3497},
	{model.VenueCFFEX, 910, 980, .02, .025, .25, .25, 19.6863, 90.4683},
	{model.VenueSHFE, 20, 20, .09, 0, .25, 1.0 / 3, 1.1166, 1.1166},
}

func priceText(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func pricingFixture(t *testing.T, c pricingCase, side derivative.OptionRight) (derivative.OptionLeg, derivative.PricingInputs) {
	t.Helper()
	f := optionSample(t, c.venue)
	if c.venue == model.VenueSHFE {
		// 独立的假想欧式期货期权，不套用当前沪铜美式条款。
		f.q.Target.Future.ID.Code = "DEMO2411"
		f.q.Target.Future.Product, f.q.Target.Future.Month = "DEMO", "2024-11"
	}
	expiry := f.q.AsOf.Add(time.Duration(c.years * 365 * 24 * float64(time.Hour)))
	f.add(t, "demo", side, priceText(c.strike), derivative.StandardSeries, model.Date(expiry.Format(time.DateOnly)))
	r := &f.catalog.Rules[0]
	r.Option.Style = derivative.European
	f.data.Quotes[0].Reported = &derivative.ReportedRisk{
		Model:            "custom",
		TheoreticalPrice: derivative.ReportedMeasure{Number: testNumber(12), Unit: r.PriceUnit},
		IV:               derivative.ReportedMeasure{Number: testNumber(31), Unit: "%"},
		Delta:            derivative.ReportedMeasure{Number: testNumber(0)},
		Gamma:            derivative.ReportedMeasure{Number: testNumber(3), Unit: "每点"},
		Theta:            derivative.ReportedMeasure{Number: testNumber(-4), Unit: "每交易日"},
		Vega:             derivative.ReportedMeasure{Number: testNumber(50), Unit: "每单位波动率"},
	}
	f.data.Dailies[0].Reported = &derivative.ReportedRisk{IV: derivative.ReportedMeasure{Number: testNumber(32), Unit: "%"}}
	book := f.options(t)
	*f.data.Quotes[0].Reported.IV.Number = model.DecimalFromInt(999)
	leg, err := book.Contract(context.Background(), f.single())
	if err != nil {
		t.Fatal(err)
	}
	at := instant(t, "2024-06-17T10:01:00+08:00")
	in := derivative.PricingInputs{
		Model: derivative.BlackScholesMerton, ExpiryAt: instant(t, expiry.Format(time.RFC3339Nano)), KnownAt: at,
		Underlying: &derivative.UnderlyingPrice{Target: f.q.Target, Price: optionNumber(t, priceText(c.spot)), PriceUnit: r.PriceUnit,
			At: at, Available: at, Reference: "synthetic-underlying"},
		Rate:       optionValue(t, priceText(c.r*10000), model.UnitBasisPoint, ""),
		Volatility: optionValue(t, priceText(c.sigma*100), model.UnitPercent, ""),
	}
	if c.venue == model.VenueSHFE {
		in.Model = derivative.Black76
	} else {
		in.DividendYield = optionValue(t, priceText(c.q), model.UnitRatio, "")
	}
	return leg.Records[0].Value, in
}

// 独立积分风险中性到期收益，不调用被测累计分布、解析价格或 Greeks 公式。
// 在收益折点处分段，余下平滑区间按复合 Simpson 法积分。
func (c pricingCase) integral(side derivative.OptionRight) float64 {
	drift := c.r - c.q
	if c.venue == model.VenueSHFE {
		drift = 0
	}
	m := (drift - c.sigma*c.sigma/2) * c.years
	w := c.sigma * math.Sqrt(c.years)
	kink := (math.Log(c.strike/c.spot) - m) / w
	sign, left, right := 1.0, kink, 12.0
	if side == derivative.Put {
		sign, left, right = -1, -12, kink
	}
	const n = 8192
	step := (right - left) / n
	sum := 0.0
	for i := 0; i <= n; i++ {
		z := left + float64(i)*step
		payoff := max(sign*(c.spot*math.Exp(m+w*z)-c.strike), 0)
		weight := 2.0
		if i == 0 || i == n {
			weight = 1
		} else if i%2 == 1 {
			weight = 4
		}
		sum += weight * payoff * math.Exp(-z*z/2)
	}
	return sum * step * math.Exp(-c.r*c.years) / (3 * math.Sqrt(2*math.Pi))
}

// 以五点差分求一阶和二阶导数，Theta 独立按减少的日历天数，Vega 按百分点。
func (c pricingCase) differences(side derivative.OptionRight) [4]float64 {
	var spot, day, vol [5]float64
	h := c.spot / 2000
	for i := range spot {
		ds, dt, dv := c, c, c
		n := float64(i - 2)
		ds.spot += n * h
		dt.years -= n / (10 * 365)
		dv.sigma += n / 2000
		spot[i], day[i], vol[i] = ds.integral(side), dt.integral(side), dv.integral(side)
	}
	first := func(v [5]float64, step float64) float64 {
		return (v[0] - 8*v[1] + 8*v[3] - v[4]) / (12 * step)
	}
	second := (-spot[4] + 16*spot[3] - 30*spot[2] + 16*spot[1] - spot[0]) / (12 * h * h)
	return [4]float64{first(spot, h), second, first(day, .1), first(vol, .05)}
}

func TestOptionPricingReferences(t *testing.T) {
	for _, tc := range pricingCases {
		for _, side := range []derivative.OptionRight{derivative.Call, derivative.Put} {
			t.Run(string(tc.venue)+"-"+string(side), func(t *testing.T) {
				leg, in := pricingFixture(t, tc, side)
				res, err := derivative.EvaluateOption(leg, in)
				if err != nil || res.Local == nil || res.Solver != nil {
					t.Fatal(err)
				}
				local := res.Local
				if local.Model != in.Model || local.Years != tc.years || local.Rate != tc.r || local.Volatility != tc.sigma ||
					(in.Model == derivative.Black76) != (local.DividendYield == nil) || local.DividendYield != nil && *local.DividendYield != tc.q {
					t.Fatal("实际参数或年化单位与输入不同", *local)
				}
				quoted := tc.call
				if side == derivative.Put {
					quoted = tc.put
				}
				priceError := math.Abs(local.TheoreticalPrice - tc.integral(side))
				if priceError > 1e-9 || math.Abs(local.TheoreticalPrice-quoted) > .00005 {
					t.Fatal("闭式解与积分或四位小数参考值不符", local.TheoreticalPrice, quoted, priceError)
				}
				var diff [4]float64
				for i, v := range tc.differences(side) {
					diff[i] = math.Abs([]float64{local.Delta, local.Gamma, local.Theta, local.Vega}[i] - v)
					if !(diff[i] < 1e-8) {
						t.Fatal("差分误差超限", diff, *local)
					}
				}
				// 模拟用户保留 14 位小数的报价。分别记录输入舍入、反解和回代误差。
				target := optionNumber(t, fmt.Sprintf("%.14f", local.TheoreticalPrice))
				leg.Quote.Last = &target
				in.Volatility, in.Implied = nil, &derivative.IVRequest{Field: derivative.PremiumLast}
				implied, err := derivative.EvaluateOption(leg, in)
				if err != nil || implied.Local == nil || !implied.Solver.Converged {
					t.Fatal(err)
				}
				input, _ := target.Rat().Float64()
				ivErr := math.Abs(implied.Local.Volatility - tc.sigma)
				residual := implied.Local.TheoreticalPrice - input
				if ivErr > 1e-10 || math.Abs(residual) > 1e-12*implied.Solver.Upper || residual != *implied.Solver.Residual {
					t.Fatal("隐波回代", ivErr, residual)
				}
				t.Logf("价格=%.12g 积分差=%.3g 差分误差=%.3g 输入舍入=%.3g 隐波误差=%.3g 回代差=%.3g", local.TheoreticalPrice, priceError, diff, input-local.TheoreticalPrice, ivErr, residual)
				if _, err := json.Marshal(implied); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
