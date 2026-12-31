package indicator_test

import (
	"math"
	"slices"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/indicator"
)

// 独立参考只读原始整数，逐窗重算均值和离均差。递推指标对每个时点
// 重新展开从首个有效样本到当前的全部权重，不复用上一个时点的输出。
func average(a []float64) float64 {
	var sum float64
	for _, x := range a {
		sum += x
	}
	return sum / float64(len(a))
}

func stddev(a []float64, ddof int) float64 {
	m := average(a)
	var sum float64
	for _, x := range a {
		sum += (x - m) * (x - m)
	}
	return math.Sqrt(sum / float64(len(a)-ddof))
}

func weighted(seed, alpha float64, a []float64) float64 {
	total, weight := 0., 1.
	for i := len(a) - 1; i >= 0; i-- {
		total += weight * alpha * a[i]
		weight *= 1 - alpha
	}
	return total + weight*seed
}

func seeded(a []float64, n int, alpha float64) []float64 {
	seed := average(a[:n])
	out := make([]float64, len(a))
	for i := n - 1; i < len(a); i++ {
		out[i] = weighted(seed, alpha, a[n:i+1])
	}
	return out
}

func TestLongReference(t *testing.T) {
	const size = 2048
	raw := make([]int64, size)
	c := make([]float64, size)
	gains, losses, returns, tr := make([]float64, size), make([]float64, size), make([]float64, size), make([]float64, size)
	for i := range c {
		raw[i] = int64(80 + (7*i*i+29*i+19)%101)
		c[i] = float64(raw[i])
		tr[i] = 2
		if i > 0 {
			d := c[i] - c[i-1]
			gains[i], losses[i] = max(d, 0), max(-d, 0)
			returns[i] = math.Log(c[i]) - math.Log(c[i-1])
			tr[i] = max(2, math.Abs(d)+1)
		}
	}
	actual := priceLines(daily(t, raw...))
	first := map[string]int{"MA": 19, "EMA": 19, "DIF": 25, "DEA": 33, "柱": 33, "RSI": 14, "K": 8, "D": 8, "J": 8, "上轨": 19, "中轨": 19, "下轨": 19, "ATR": 13, "HV": 20}
	for name, start := range first {
		for i := range start {
			check(t, name, i, actual[name].Values[i], indicator.Warmup)
		}
	}
	var maxErr float64
	compared := 0
	verify := func(name string, i int, want float64) {
		v := actual[name].Values[i]
		check(t, name, i, v, want)
		maxErr = max(maxErr, math.Abs(*v.Number-want))
		compared++
	}
	fast, slow, ema := seeded(c, 12, 2./13), seeded(c, 26, 2./27), seeded(c, 20, 2./21)
	g, l := seeded(gains[1:], 14, 1./14), seeded(losses[1:], 14, 1./14)
	atr := seeded(tr, 14, 1./14)
	var rsv, k, dif []float64
	for i := range c {
		if i >= 8 {
			window := c[i-8 : i+1]
			lo, hi := slices.Min(window)-1, slices.Max(window)+1
			rsv = append(rsv, 100*(c[i]-lo)/(hi-lo))
			kk := weighted(50, 1./3, rsv)
			k = append(k, kk)
			dd := weighted(50, 1./3, k)
			verify("K", i, kk)
			verify("D", i, dd)
			verify("J", i, 3*kk-2*dd)
		}
		if i >= 13 {
			verify("ATR", i, atr[i])
		}
		if i >= 14 {
			verify("RSI", i, 100-100/(1+g[i-1]/l[i-1]))
		}
		if i >= 19 {
			window := c[i-19 : i+1]
			m, std := average(window), stddev(window, 0)
			verify("MA", i, m)
			verify("EMA", i, ema[i])
			verify("上轨", i, m+2*std)
			verify("中轨", i, m)
			verify("下轨", i, m-2*std)
		}
		if i >= 20 {
			verify("HV", i, stddev(returns[i-19:i+1], 1)*math.Sqrt(252))
		}
		if i >= 25 {
			d := fast[i] - slow[i]
			dif = append(dif, d)
			verify("DIF", i, d)
			if i >= 33 {
				a := weighted(average(dif[:9]), 2./10, dif[9:])
				verify("DEA", i, a)
				verify("柱", i, d-a)
			}
		}
	}
	t.Logf("14 条输出共 %d 个有效值，最大绝对误差 %.3g", compared, maxErr)
}
