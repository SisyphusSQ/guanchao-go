package indicator_test

import (
	"context"
	"math/big"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/indicator"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// 从最早一日逐天更新每个整数价位。这里不做区间合并，不在计算中舍入。
// 与生产实现反向复算的每档权重、均价、获利、分位和峰值独立对照。
func TestCYQDailyReference(t *testing.T) {
	const n = 127
	const last = 37
	var quotes []cyqQuote
	var dense [last + 1]big.Rat
	for i := range n {
		low := int64(3 + (i*47)%21)
		high := low + int64((i*11)%15)
		volume := int64(1 + (i*73)%139)
		quotes = append(quotes, cyqQuote{low, high, (low + high) / 2, volume})
		a := big.NewRat(73*volume, 100*997)
		if i == 0 {
			a.SetInt64(1)
		}
		original := new(big.Rat).Sub(big.NewRat(1, 1), a)
		portion := new(big.Rat).Quo(a, big.NewRat(high-low+1, 1))
		for j := range dense {
			dense[j].Mul(&dense[j], original)
			if low <= int64(j) && int64(j) <= high {
				dense[j].Add(&dense[j], portion)
			}
		}
	}
	p := cyqParams
	p.Decay = must(model.ParseDecimal("0.73"))
	in := cyqInput(t, quotes, balance(0, 997))
	got := must(indicator.CYQ(context.Background(), in, p)).Estimate
	totalWeight(t, got)
	var expanded [last + 1]big.Rat
	for _, b := range got.Distribution {
		start, end := b.Low.Rat().Num().Int64(), b.High.Rat().Num().Int64()
		for j := start; j <= end; j++ {
			expanded[j].Set(b.PerTick)
		}
	}
	diff := func(a, b *big.Rat) float64 {
		d := new(big.Rat).Sub(a, b)
		x, _ := d.Abs(d).Float64()
		return x
	}
	var avg, profit, cumulative big.Rat
	var maxDiff float64
	peak := 0
	bounds := map[int64]model.Decimal{}
	for i := range dense {
		maxDiff = max(maxDiff, diff(&dense[i], &expanded[i]))
		if dense[i].Cmp(&dense[peak]) > 0 {
			peak = i
		}
		avg.Add(&avg, new(big.Rat).Mul(&dense[i], big.NewRat(int64(i), 1)))
		if int64(i) < quotes[n-1].close {
			profit.Add(&profit, &dense[i])
		}
		cumulative.Add(&cumulative, &dense[i])
		for _, percent := range []int64{5, 15, 85, 95} {
			if _, ok := bounds[percent]; !ok && cumulative.Cmp(big.NewRat(percent, 100)) >= 0 {
				bounds[percent] = model.DecimalFromInt(int64(i))
			}
		}
	}
	avgDiff, profitDiff := diff(&avg, got.AverageCost), diff(&profit, got.ProfitRatio)
	t.Logf("逐档最大绝对误差 %.3g，均价 %.3g，获利比例 %.3g", maxDiff, avgDiff, profitDiff)
	if maxDiff > n*1e-18 || avgDiff > last*n*1e-18 || profitDiff > n*1e-18 {
		t.Fatal("超过逐批舍入误差上界")
	}
	if got.Cost70.Low != bounds[15] || got.Cost70.High != bounds[85] || got.Cost90.Low != bounds[5] || got.Cost90.High != bounds[95] {
		t.Fatal("分位边界不符")
	}
	if len(got.Peaks) != 1 || got.Peaks[0].Low != model.DecimalFromInt(int64(peak)) {
		t.Fatalf("主峰 %v 预期 %d", got.Peaks, peak)
	}
}

func TestCYQFinePriceScale(t *testing.T) {
	// 10^18+1 个价档，只需一条连续区间。精度上限时不能用 int64 存储 11 元的档位编号。
	in := cyqInput(t, []cyqQuote{{10, 11, 11, 100}}, balance(0, 100))
	p := cyqParams
	p.Scale = 18
	e := must(indicator.CYQ(context.Background(), in, p)).Estimate
	totalWeight(t, e)
	if len(e.Distribution) != 1 {
		t.Fatal("应仅有一段")
	}
	fraction(t, "均价", e.AverageCost, "21/2")
	fraction(t, "单档权重", e.Distribution[0].PerTick, "1/1000000000000000001")
	fraction(t, "获利", e.ProfitRatio, "1000000000000000000/1000000000000000001")
	costRange(t, e.Cost70, "10.150000000000000000", "10.850000000000000000", "1/30")
	costRange(t, e.Cost90, "10.050000000000000000", "10.950000000000000000", "3/70")
}
