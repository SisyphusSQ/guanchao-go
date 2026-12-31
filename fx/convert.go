package fx

import (
	"math/big"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Format 是请求的显示方向、基准币数量和小数精度。默认舍入模式为精确，否则报错。
type Format struct {
	Pair     Pair
	Quantity model.Decimal
	Scale    int
	Rounding model.Rounding
}

// Conversion 始终由原始报价直接计算。Rounded 表示至少一侧有实际舍入。
type Conversion struct {
	Format   Format
	Prices   Prices
	Origin   model.Origin
	Inverted bool
	Rounded  bool
}

func (f Format) validate(source Pair) error {
	if err := f.Pair.validate(); err != nil {
		return err
	}
	if f.Pair != source && f.Pair != (Pair{Base: source.Counter, Counter: source.Base}) {
		return ErrPair
	}
	if f.Quantity.Sign() <= 0 {
		return ErrQuantity
	}
	if f.Scale < 0 || f.Scale > model.MaxDecimalScale {
		return model.ErrDecimalOverflow
	}
	if f.Rounding > model.RoundTowardZero {
		return model.ErrInvalidRounding
	}
	return nil
}

// 换算前先对换双边方向。只在最终展示精度舍入一次，不复用已舍入的每单位结果。
func convert(q Quote, f Format) (Conversion, error) {
	c := Conversion{Format: f, Origin: model.OriginDerived, Inverted: q.Key.Pair != f.Pair}
	p := q.Prices
	if c.Inverted {
		p.Bid, p.Ask = p.Ask, p.Bid
	}
	for _, side := range []struct {
		raw *model.Decimal
		dst **model.Decimal
	}{{p.Rate, &c.Prices.Rate}, {p.Bid, &c.Prices.Bid}, {p.Ask, &c.Prices.Ask}} {
		if side.raw == nil {
			continue
		}
		unit := new(big.Rat)
		if c.Inverted {
			unit.Quo(q.Quantity.Rat(), side.raw.Rat())
		} else {
			unit.Quo(side.raw.Rat(), q.Quantity.Rat())
		}
		exact := unit.Mul(unit, f.Quantity.Rat())
		value, err := model.FromRat(exact, f.Scale, f.Rounding)
		if err != nil {
			return Conversion{}, err
		}
		if value.Sign() == 0 {
			return Conversion{}, model.ErrInexact
		}
		c.Rounded = c.Rounded || exact.Cmp(value.Rat()) != 0
		*side.dst = &value
	}
	return c, nil
}
