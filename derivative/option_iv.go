package derivative

import (
	"errors"
	"math"

	"github.com/SisyphusSQ/guanchao-go/model"
)

var (
	// ErrIVNoSolution 表示价格不在有限正波动率对应的开区间。
	ErrIVNoSolution = errors.New("no positive finite implied volatility")
	// ErrIVConvergence 表示反解达到迭代上限，未同时满足价格和波动率要求。
	ErrIVConvergence = errors.New("implied volatility did not converge")
)

// IVRequest 指定原始报价字段和二分迭代上限。MaxIterations 为零时使用 96 次。
type IVRequest struct {
	Field         PremiumField
	MaxIterations int
}

// IVStatus 保存原始目标价、理论上下界和求解状态。Residual 是最后一次
// 计算价减目标价，未迭代时为空。只有 Converged 后才能使用 Local.Volatility。
type IVStatus struct {
	Premium       model.Decimal
	Lower, Upper  float64
	Iterations    int
	MaxIterations int
	Residual      *float64
	Converged     bool
}

// 使用相对价格上界的容差，避免按固定的人民币绝对值处理指数点、元/吨和元/份。
// 波动率阈值以年化小数计，边界保护量按 float64 在 1 处相邻值的间隔计算。
const (
	priceTolerance = 1e-12
	volTolerance   = 1e-10
	edgeTolerance  = 16 * 0x1p-52
)

func (p blackParams) implied(leg OptionLeg, request IVRequest) (float64, *IVStatus, error) {
	if request.MaxIterations < 0 {
		return 0, nil, ErrPricingInput
	}
	if request.MaxIterations == 0 {
		request.MaxIterations = 96
	}
	premium, err := leg.premium(request.Field)
	if err != nil {
		return 0, nil, err
	}
	status := &IVStatus{Premium: *premium, Lower: p.lower, Upper: p.upper, MaxIterations: request.MaxIterations}
	market, exact := premium.Rat().Float64()
	if !exact && (market == p.lower || market == p.upper) {
		return 0, status, ErrPricingPrecision
	}
	if market <= p.lower || market >= p.upper {
		return 0, status, ErrIVNoSolution
	}
	if min(market-p.lower, p.upper-market) <= edgeTolerance*p.upper {
		return 0, status, ErrPricingPrecision
	}

	// 从总标准差 1 开始扩区间，不把年化波动率超过 100% 等同于无解。
	lo, hi := 0.0, 1/p.root
	for {
		price, _ := p.price(hi)
		if !finiteNumber(price) || !finiteNumber(hi) {
			return 0, status, ErrPricingPrecision
		}
		if price >= market {
			break
		}
		lo, hi = hi, 2*hi
	}
	var residual float64
	status.Residual = &residual
	for status.Iterations < request.MaxIterations {
		mid := lo + (hi-lo)/2
		if mid == lo || mid == hi {
			return 0, status, ErrPricingPrecision
		}
		price, _ := p.price(mid)
		if !finiteNumber(price) {
			return 0, status, ErrPricingPrecision
		}
		status.Iterations++
		residual = price - market
		tolerance := volTolerance * mid
		if math.Abs(residual) <= priceTolerance*p.upper && hi-lo <= tolerance {
			// 深度实值或接近价格上界时，多个波动率可能映射为同一浮点价。
			// 必须在承诺的波动率误差内找到严格跨过目标价的两端。
			below, _ := p.price(mid - tolerance)
			above, _ := p.price(mid + tolerance)
			if !(below < market && market < above) {
				return 0, status, ErrPricingPrecision
			}
			status.Converged = true
			return mid, status, nil
		}
		if residual < 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return 0, status, ErrIVConvergence
}
