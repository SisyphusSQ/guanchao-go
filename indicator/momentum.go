package indicator

import (
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// RSI 以连续 n 次收盘价变化的平均涨额、平均跌额起步，此后用 Wilder 平滑。
// 只有下跌时为 0，只有上涨时为 100，两者皆零时缺失。
func RSI(bars []stock.Bar, n int) (Line, error) {
	if n < 1 {
		return Line{}, model.ErrInvalidRequest
	}
	input, _, err := prices(bars, false)
	if err != nil {
		return Line{}, err
	}
	line := newLine(bars, model.UnitPercent, "")
	var gain, loss smooth
	for i, p := range input {
		if p.gap {
			gain, loss = smooth{}, smooth{}
			line.Values[i].Missing = Gap
			continue
		}
		if i == 0 || input[i-1].gap {
			line.Values[i].Missing = Warmup
			continue
		}
		change := difference(p.raw, input[i-1].raw)
		gain.add(max(change, 0), n, 1/float64(n))
		switch {
		case !loss.add(max(-change, 0), n, 1/float64(n)):
			line.Values[i].Missing = Warmup
		case gain.mean+loss.mean == 0:
			line.Values[i].Missing = ZeroDenominator
		default:
			line.Values[i] = number(100 * (gain.mean / (gain.mean + loss.mean)))
		}
	}
	return line, nil
}

// KDJLines 保留两次平滑结果和未截断的 J 值。
type KDJLines struct {
	K, D, J Line
}

// KDJ 用 n 根最高价和最低价定位本根收盘价。K、D 初值均为 50，
// 依次以 1/k、1/d 的权重更新。窗口无振幅时恢复初值。
func KDJ(bars []stock.Bar, n, k, d int) (KDJLines, error) {
	if n < 1 || k < 1 || d < 1 {
		return KDJLines{}, model.ErrInvalidRequest
	}
	input, _, err := prices(bars, true)
	if err != nil {
		return KDJLines{}, err
	}
	line := func() Line { return newLine(bars, model.UnitPercent, "") }
	out := KDJLines{K: line(), D: line(), J: line()}
	kk, dd := 50.0, 50.0
	windows(input, n, func(i int, w moments, missing Missing) {
		if missing == "" && w.high.Cmp(w.low) == 0 {
			missing = ZeroDenominator
		}
		if missing != "" {
			kk, dd = 50, 50
			out.K.Values[i].Missing = missing
			out.D.Values[i].Missing = missing
			out.J.Values[i].Missing = missing
			return
		}
		rsv := 100 * (difference(input[i].raw, w.low) / difference(w.high, w.low))
		kk += (rsv - kk) / float64(k)
		dd += (kk - dd) / float64(d)
		out.K.Values[i], out.D.Values[i], out.J.Values[i] = number(kk), number(dd), number(3*kk-2*dd)
	})
	return out, nil
}
