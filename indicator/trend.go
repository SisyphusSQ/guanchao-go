package indicator

import (
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// MA 计算最近 n 根收盘价的算术平均，n 至少为 1。
func MA(bars []stock.Bar, n int) (Line, error) {
	if n < 1 {
		return Line{}, model.ErrInvalidRequest
	}
	input, currency, err := prices(bars, false)
	if err != nil {
		return Line{}, err
	}
	line := newLine(bars, model.UnitCurrency, currency)
	windows(input, n, func(i int, w moments, missing Missing) {
		if missing != "" {
			line.Values[i].Missing = missing
			return
		}
		line.Values[i] = number(w.mean)
	})
	return line, nil
}

// EMA 以首 n 根收盘价的均值为初值，此后权重为 2/(n+1)。
func EMA(bars []stock.Bar, n int) (Line, error) {
	if n < 1 {
		return Line{}, model.ErrInvalidRequest
	}
	input, currency, err := prices(bars, false)
	if err != nil {
		return Line{}, err
	}
	line := newLine(bars, model.UnitCurrency, currency)
	var ema smooth
	for i, p := range input {
		switch {
		case p.gap:
			ema = smooth{}
			line.Values[i].Missing = Gap
		case ema.add(p.close, n, 2/(float64(n)+1)):
			line.Values[i] = number(ema.mean)
		default:
			line.Values[i].Missing = Warmup
		}
	}
	return line, nil
}

// 直接递推收盘价与 EMA 的差，避免从两个已舍入的均线值相减。
// 当期差 = (上期差 + 本次涨跌额) × (1 - 当期权重)。
func nextLag(lag, change float64, count, n int) float64 {
	if count <= n {
		return (lag + change) * (float64(count-1) / float64(count))
	}
	return (lag + change) * (float64(n-1) / (float64(n) + 1))
}

// MACDLines 的 DIF 可先于 DEA 和 Histogram 预热完毕，柱值为一倍差。
type MACDLines struct {
	DIF, DEA, Histogram Line
}

// MACD 计算快慢 EMA 差、该差的信号 EMA 和柱值。要求 1 ≤ fast < slow，signal ≥ 1。
func MACD(bars []stock.Bar, fast, slow, signal int) (MACDLines, error) {
	if fast < 1 || slow <= fast || signal < 1 {
		return MACDLines{}, model.ErrInvalidRequest
	}
	input, currency, err := prices(bars, false)
	if err != nil {
		return MACDLines{}, err
	}
	line := func() Line { return newLine(bars, model.UnitCurrency, currency) }
	out := MACDLines{DIF: line(), DEA: line(), Histogram: line()}
	var fastLag, slowLag float64
	var count int
	var avg smooth
	for i, p := range input {
		dif, dea, hist := &out.DIF.Values[i], &out.DEA.Values[i], &out.Histogram.Values[i]
		if p.gap {
			fastLag, slowLag, count, avg = 0, 0, 0, smooth{}
			dif.Missing, dea.Missing, hist.Missing = Gap, Gap, Gap
			continue
		}
		count++
		if count > 1 {
			change := difference(p.raw, input[i-1].raw)
			fastLag = nextLag(fastLag, change, count, fast)
			slowLag = nextLag(slowLag, change, count, slow)
		}
		if count < slow {
			dif.Missing, dea.Missing, hist.Missing = Warmup, Warmup, Warmup
			continue
		}
		d := slowLag - fastLag
		*dif = number(d)
		if !avg.add(d, signal, 2/(float64(signal)+1)) {
			dea.Missing, hist.Missing = Warmup, Warmup
			continue
		}
		*dea, *hist = number(avg.mean), number(d-avg.mean)
	}
	return out, nil
}
