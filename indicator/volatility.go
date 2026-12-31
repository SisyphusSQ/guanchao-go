package indicator

import (
	"math"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Bands 按收盘价的币种和计价单位表示三条布林带。
type Bands struct {
	Middle, Upper, Lower Line
}

// BOLL 以 n 根收盘价的 MA 为中轨，按总体标准差的倍数构造上下轨。
// multiplier 须为有限正数。
func BOLL(bars []stock.Bar, n int, multiplier float64) (Bands, error) {
	if n < 1 || !(multiplier > 0) || math.IsInf(multiplier, 1) {
		return Bands{}, model.ErrInvalidRequest
	}
	input, currency, err := prices(bars, false)
	if err != nil {
		return Bands{}, err
	}
	line := func() Line { return newLine(bars, model.UnitCurrency, currency) }
	out := Bands{Middle: line(), Upper: line(), Lower: line()}
	windows(input, n, func(i int, w moments, missing Missing) {
		if missing != "" {
			out.Middle.Values[i].Missing = missing
			out.Upper.Values[i].Missing = missing
			out.Lower.Values[i].Missing = missing
			return
		}
		offset := multiplier * math.Sqrt(w.m2/float64(n))
		if math.IsInf(offset, 1) {
			err = model.ErrInvalidRequest
			return
		}
		out.Middle.Values[i], out.Upper.Values[i], out.Lower.Values[i] = number(w.mean), number(w.mean+offset), number(w.mean-offset)
	})
	if err != nil {
		return Bands{}, err
	}
	return out, nil
}

// ATR 对真实波幅做 Wilder 平滑，首根取高低差，先累积 n 根计算初值。
func ATR(bars []stock.Bar, n int) (Line, error) {
	if n < 1 {
		return Line{}, model.ErrInvalidRequest
	}
	input, currency, err := prices(bars, true)
	if err != nil {
		return Line{}, err
	}
	line := newLine(bars, model.UnitCurrency, currency)
	var avg smooth
	for i, p := range input {
		if p.gap {
			line.Values[i].Missing = Gap
			avg = smooth{}
			continue
		}
		high, low := p.high, p.low
		if i > 0 && !input[i-1].gap {
			prev := input[i-1].raw
			if prev.Cmp(high) > 0 {
				high = prev
			} else if prev.Cmp(low) < 0 {
				low = prev
			}
		}
		tr := difference(high, low)
		if avg.add(tr, n, 1/float64(n)) {
			line.Values[i] = number(avg.mean)
		} else {
			line.Values[i].Missing = Warmup
		}
	}
	return line, nil
}

// Annualization 声明每年假设的同频收益观测数。Period 必须与输入一致。
type Annualization struct {
	Period         stock.Period
	PeriodsPerYear int
}

// HistoricalVolatility 返回最近 n 次相邻收盘对数收益的样本标准差乘年化因子。
// n 至少为 2，结果是小数比率，0.2 表示 20%。
func HistoricalVolatility(bars []stock.Bar, n int, annual Annualization) (Line, error) {
	p := annual.Period
	if n < 2 || annual.PeriodsPerYear < 1 || len(bars) > 0 && p != bars[0].Period ||
		p != stock.Day && p != stock.Week && p != stock.Month && width(p) == 0 {
		return Line{}, model.ErrInvalidRequest
	}
	input, _, err := prices(bars, false)
	if err != nil {
		return Line{}, err
	}
	line := newLine(bars, model.UnitRatio, "")
	returns := make([]price, len(input))
	for i, p := range input {
		if p.gap || i == 0 || input[i-1].gap {
			returns[i].gap = true
			continue
		}
		prev := input[i-1].close
		// 小变动避免先除后减的消去误差，大幅下跌避免相对变化舍入为 -1。
		if p.close < prev/2 {
			returns[i].close = math.Log(p.close / prev)
		} else {
			returns[i].close = math.Log1p(difference(p.raw, input[i-1].raw) / prev)
		}
	}
	windows(returns, n, func(i int, w moments, missing Missing) {
		if missing != "" {
			if missing == Gap && !input[i].gap {
				missing = Warmup
			}
			line.Values[i].Missing = missing
			return
		}
		line.Values[i] = number(math.Sqrt(w.m2 / float64(n-1) * float64(annual.PeriodsPerYear)))
	})
	return line, nil
}
