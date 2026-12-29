package indicator

import (
	"context"
	"math/big"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// 价档按整数编号。用任意精度整数表示最高价后一档，避免边界进位溢出。
type grid struct {
	scale int
	unit  *big.Int
}

func (g grid) level(price model.Decimal) *big.Int {
	r := price.Rat()
	return r.Mul(r, new(big.Rat).SetInt(g.unit)).Num()
}

func (g grid) price(level *big.Int) (model.Decimal, error) {
	return model.FromRat(new(big.Rat).SetFrac(level, g.unit), g.scale, model.RoundExact)
}

type edge struct {
	level *big.Int
	delta *big.Rat
}

// 从最后一个交易日往回算每批成交留下的权重。均匀分配只需登记低价处增加、
// 高价后一档减少两个事件，空间随天数增长，不依赖区间内有多少价档。
func (g grid) edges(ctx context.Context, days []CYQDay) ([]edge, error) {
	var out []edge
	left := big.NewRat(1, 1)
	for i := len(days) - 1; i >= 0 && left.Sign() > 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d := days[i]
		if d.Replacement.Sign() == 0 {
			continue
		}
		// 若逐日连乘任意整股分母，分数长度会随历史增长。在分配整批权重时
		// 固定 18 位，并从同一余额扣减。初始批接收余数，最终权重和严格为 1。
		rounded, err := model.FromRat(new(big.Rat).Mul(left, d.Replacement), model.MaxDecimalScale, model.RoundHalfEven)
		if err != nil {
			return nil, err
		}
		if rounded.Sign() == 0 {
			continue
		}
		weight := rounded.Rat()
		left.Sub(left, weight)
		start, end := g.level(d.Low), g.level(d.High)
		end.Add(end, big.NewInt(1))
		count := new(big.Int).Sub(end, start)
		perTick := new(big.Rat).Quo(weight, new(big.Rat).SetInt(count))
		out = append(out, edge{start, perTick}, edge{end, new(big.Rat).Neg(perTick)})
	}
	slices.SortFunc(out, func(a, b edge) int { return a.level.Cmp(b.level) })
	return out, nil
}

// 累计权重首次达到目标的价档。区间内第 j 档的累计增量是 j × perTick，
// 所以相对起点的下标为 ceil((target-before)/perTick)-1，恰好等于目标时不进一档。
func quantileOffset(target, before, perTick *big.Rat) *big.Int {
	x := new(big.Rat).Sub(target, before)
	x.Quo(x, perTick)
	n := new(big.Int).Sub(x.Num(), big.NewInt(1))
	return n.Quo(n, x.Denom())
}

func interval(low, high model.Decimal) CostInterval {
	width := new(big.Rat).Sub(high.Rat(), low.Rat())
	total := new(big.Rat).Add(high.Rat(), low.Rat())
	return CostInterval{Low: low, High: high, Concentration: width.Quo(width, total)}
}

func distribution(ctx context.Context, days []CYQDay, scale int) (*CYQEstimate, error) {
	g := grid{scale: scale, unit: new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)}
	edges, err := g.edges(ctx, days)
	if err != nil {
		return nil, err
	}
	last := days[len(days)-1]
	closeLevel := g.level(last.Close)
	out := &CYQEstimate{Date: last.Shares.Date, Estimated: true, AverageCost: new(big.Rat), ProfitRatio: new(big.Rat)}
	targets := [...]*big.Rat{big.NewRat(5, 100), big.NewRat(15, 100), big.NewRat(85, 100), big.NewRat(95, 100)}
	var quantiles [4]model.Decimal
	q := 0
	var start *big.Int
	var density, cumulative, peak big.Rat
	for i := 0; i < len(edges); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := edges[i].level
		var change big.Rat
		for i < len(edges) && edges[i].level.Cmp(end) == 0 {
			change.Add(&change, edges[i].delta)
			i++
		}
		if change.Sign() == 0 {
			continue
		}
		if density.Sign() > 0 {
			// [start,end) 是常量密度区间，输出转换成含首尾两个价档的闭区间。
			low, err := g.price(start)
			if err != nil {
				return nil, err
			}
			high, err := g.price(new(big.Int).Sub(end, big.NewInt(1)))
			if err != nil {
				return nil, err
			}
			count := new(big.Int).Sub(end, start)
			mass := new(big.Rat).Mul(&density, new(big.Rat).SetInt(count))
			band := CostBand{Low: low, High: high, Weight: mass, PerTick: new(big.Rat).Set(&density)}
			out.Distribution = append(out.Distribution, band)
			if density.Cmp(&peak) > 0 {
				peak.Set(&density)
				out.Peaks = nil
			}
			if density.Cmp(&peak) == 0 {
				out.Peaks = append(out.Peaks, band)
			}
			mid := new(big.Rat).Add(low.Rat(), high.Rat())
			mid.Quo(mid, big.NewRat(2, 1))
			out.AverageCost.Add(out.AverageCost, mid.Mul(mid, mass))
			if closeLevel.Cmp(end) >= 0 {
				out.ProfitRatio.Add(out.ProfitRatio, mass)
			} else if closeLevel.Cmp(start) > 0 {
				below := new(big.Int).Sub(closeLevel, start)
				out.ProfitRatio.Add(out.ProfitRatio, new(big.Rat).Mul(&density, new(big.Rat).SetInt(below)))
			}
			after := new(big.Rat).Add(&cumulative, mass)
			for q < len(targets) && after.Cmp(targets[q]) >= 0 {
				at := quantileOffset(targets[q], &cumulative, &density)
				quantiles[q], err = g.price(at.Add(at, start))
				if err != nil {
					return nil, err
				}
				q++
			}
			cumulative.Set(after)
		}
		density.Add(&density, &change)
		start = end
	}
	out.Cost70 = interval(quantiles[1], quantiles[2])
	out.Cost90 = interval(quantiles[0], quantiles[3])
	return out, nil
}
