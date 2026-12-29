// Package indicator 用调用方提供的资料离线计算技术指标和筹码估算，不查询行情。
// 技术指标与输入 K 线逐行对齐，不排序、不补价。日线用 stock.Day 包装 DailyBar，
// 漏报须保留 Incomplete 行。CYQ 另用核过应报日期的日线、股本与复权资料，
// 按日期升序列出计算依据，给出最后报价日的成本分布估算。
package indicator

import (
	"fmt"
	"math/big"
	"time"

	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// Missing 是某个指标在该位置没有数值的原因。
type Missing string

const (
	Warmup          Missing = "warmup"           // 连续有效样本尚未攒满窗口。
	Gap             Missing = "gap"              // 输入缺失、未定稿或不能作为完整样本。
	ZeroDenominator Missing = "zero_denominator" // 完整样本的分母为零。
	NoBaseline      Missing = "no_baseline"      // 历史交易日缺少相同进度的累计量。
)

// Value 保留统计量的近似值。缺失时 Number 为 nil，真实零的 Number 指向 0。
type Value struct {
	Number  *float64 `json:"number"`
	Missing Missing  `json:"missing,omitempty"`
}

func number(x float64) Value { return Value{Number: &x} }

// Line 是本地推导的统计序列，Values[i] 对应输入第 i 根 K 线结束时可算的值。
// 金额维度为每股货币主单位，百分值以 100 表示整体，小数比率以 1 表示整体。
type Line struct {
	Period   stock.Period
	Unit     model.Unit
	Currency model.Currency `json:",omitempty"`
	Values   []Value
}

func newLine(bars []stock.Bar, unit model.Unit, currency model.Currency) Line {
	line := Line{Unit: unit, Currency: currency, Values: make([]Value, len(bars))}
	if len(bars) > 0 {
		line.Period = bars[0].Period
	}
	return line
}

func invalidRow(i int, cause error) error {
	return fmt.Errorf("indicator[%d]: %w: %w", i, model.ErrData, cause)
}

func width(period stock.Period) time.Duration {
	switch period {
	case stock.Minute1:
		return time.Minute
	case stock.Minute5:
		return 5 * time.Minute
	case stock.Minute15:
		return 15 * time.Minute
	case stock.Minute30:
		return 30 * time.Minute
	case stock.Minute60:
		return time.Hour
	}
	return 0
}

// 只消费已归一的字段。分钟排序使用实际区间，避免混用原生起点与合成终点标签。
func checkBars(bars []stock.Bar) error {
	for i := range bars {
		b, first := &bars[i], &bars[0]
		if b.ID != first.ID || b.Basis != first.Basis ||
			b.Basis == stock.Adjusted && (b.Version == "" || b.Version != first.Version) {
			return invalidRow(i, stock.ErrBarTerms)
		}
		if i == 0 {
			if b.ID.Validate() != nil || b.ID.Asset != model.AssetStock {
				return invalidRow(i, model.ErrInvalidInstrumentID)
			}
			if b.Basis != stock.Unadjusted && b.Basis != stock.Adjusted {
				return invalidRow(i, stock.ErrPriceBasis)
			}
		}
		if !b.Incomplete && b.Status != stock.Final && b.Status != stock.Provisional {
			return invalidRow(i, model.ErrInvalidValue)
		}
		if b.Period != first.Period || b.Date.Validate() != nil || i > 0 && b.Date < bars[i-1].Date {
			return invalidRow(i, stock.ErrBarAlignment)
		}
		if b.Period != stock.Week && b.Period != stock.Month && b.Window.Dates != (model.DateRange{}) &&
			(b.Window.Dates.Start != b.Date || b.Window.Dates.End != b.Date) {
			return invalidRow(i, stock.ErrBarAlignment)
		}
		times := b.Window.Times
		switch b.Period {
		case stock.Day, stock.Week, stock.Month:
			if times != nil || b.Window.Short || i > 0 && b.Date == bars[i-1].Date {
				return invalidRow(i, stock.ErrBarAlignment)
			}
			if b.Period != stock.Day && (!b.Window.Dates.Contains(b.Date) || b.Window.Dates.Validate() != nil ||
				i > 0 && b.Window.Dates.Start <= bars[i-1].Window.Dates.End) {
				return invalidRow(i, stock.ErrBarAlignment)
			}
		default:
			w := width(b.Period)
			if w == 0 || times == nil || times.Validate() != nil || !times.Start.Before(times.End) ||
				i > 0 && times.Start.Before(bars[i-1].Window.Times.End) {
				return invalidRow(i, stock.ErrBarAlignment)
			}
			if d := times.End.Sub(times.Start); d > w || b.Window.Short != (d < w) {
				return invalidRow(i, stock.ErrBarAlignment)
			}
		}
	}
	return nil
}

type price struct {
	close          float64
	raw, high, low *big.Rat
	gap            bool
}

// 精确求差后再转为统计量，避免相近价格在 binary64 中先舍入为同一值。
func difference(a, b *big.Rat) float64 {
	d, _ := new(big.Rat).Sub(a, b).Float64()
	return d
}

// 收盘价指标不要求高低价。
func prices(bars []stock.Bar, needRange bool) ([]price, model.Currency, error) {
	if err := checkBars(bars); err != nil {
		return nil, "", err
	}
	var currency model.Currency
	out := make([]price, len(bars))
	for i := range bars {
		b, p := &bars[i], &out[i]
		if b.Incomplete || b.Status != stock.Final || b.Window.Short {
			p.gap = true
			continue
		}
		if v := b.Volume.Normalized; v.Number != nil {
			if v.Validate() != nil || v.Unit != model.UnitShare || v.Number.Sign() < 0 {
				return nil, "", invalidRow(i, model.ErrInvalidValue)
			}
			if v.Number.Sign() == 0 {
				p.gap = true
				continue
			}
		}
		var exact [3]*big.Rat
		for j, v := range [...]model.Value{b.Close.Normalized, b.High.Normalized, b.Low.Normalized} {
			if j != 0 && !needRange {
				break
			}
			if v.Number == nil {
				p.gap = true
				break
			}
			if v.Validate() != nil || v.Unit != model.UnitCurrency || v.Number.Sign() <= 0 {
				return nil, "", invalidRow(i, model.ErrInvalidValue)
			}
			if currency == "" {
				currency = v.Currency
			} else if currency != v.Currency {
				return nil, "", invalidRow(i, stock.ErrBarTerms)
			}
			exact[j] = v.Number.Rat()
		}
		if p.gap {
			continue
		}
		p.raw, p.high, p.low = exact[0], exact[1], exact[2]
		p.close, _ = p.raw.Float64()
		if needRange && (p.high.Cmp(p.raw) < 0 || p.low.Cmp(p.raw) > 0) {
			return nil, "", invalidRow(i, model.ErrInvalidValue)
		}
	}
	return out, currency, nil
}
