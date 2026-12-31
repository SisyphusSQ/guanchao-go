package signal

import (
	"errors"
	"math/big"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 只从定稿日线或单独核实的收盘记录取价。快照最新价不能代替收盘。
func (d *LimitDay) observations(in LimitInput, asOf time.Time) error {
	if in.Daily != nil && in.FinalClose != nil {
		return model.ErrInvalidRequest
	}
	if in.Base != nil {
		if err := d.read(*in.Base, &d.Base); err != nil {
			return err
		}
	}
	if q := in.Quote; q != nil {
		if q.ID != d.ID || q.Date != d.Date || q.Basis != stock.Unadjusted || q.Version == "" || q.Meta.Validate() != nil ||
			q.Meta.Origin != model.OriginRaw || q.Meta.Coverage.Market != d.ID.Market ||
			q.Meta.Coverage.Dates == nil || !q.Meta.Coverage.Dates.Contains(d.Date) ||
			q.At != nil && q.At.Time().After(asOf) {
			return model.ErrInvalidResult
		}
		source := q.Meta
		d.QuoteSource, d.QuoteVersion = &source, q.Version
		for _, item := range []struct {
			v   *model.Conversion
			dst **model.Decimal
		}{
			{q.Fields.PreviousClose, &d.Base}, {q.Fields.UpperLimit, &d.Upper.Reported}, {q.Fields.LowerLimit, &d.Lower.Reported},
		} {
			if item.v == nil || item.v.Normalized.Number == nil {
				continue
			}
			if err := d.read(item.v.Normalized, item.dst); err != nil {
				return err
			}
		}
	}
	if in.Daily != nil {
		r := in.Daily.Result
		if err := r.Err(); err != nil {
			return err
		}
		if len(r.Records) != 1 || len(in.Daily.Gaps) > 0 || len(in.Daily.Conflicts) > 0 {
			return ErrLimitPrice
		}
		row := r.Records[0]
		m := r.Meta
		if row.Meta != nil {
			m = *row.Meta
		}
		b := row.Value
		if m.Origin != model.OriginRaw || m.Coverage.Dates == nil || !m.Coverage.Dates.Contains(d.Date) ||
			b.ID != d.ID || b.Date != d.Date || b.Status != stock.Final || b.Basis != stock.Unadjusted {
			return model.ErrInvalidResult
		}
		if v := b.Volume.Normalized; v.Number == nil || v.Number.Sign() <= 0 || v.Unit != model.UnitShare {
			return ErrLimitPrice
		}
		d.DailySource, d.DailyVersion = &m, b.Version
		for _, item := range []struct {
			v   model.Value
			dst **model.Decimal
		}{
			{b.Open.Normalized, &d.Open}, {b.High.Normalized, &d.High}, {b.Low.Normalized, &d.Low}, {b.Close.Normalized, &d.Close},
		} {
			if err := d.read(item.v, item.dst); err != nil {
				return err
			}
		}
		if d.Low.Cmp(*d.Open) > 0 || d.Low.Cmp(*d.Close) > 0 || d.High.Cmp(*d.Open) < 0 || d.High.Cmp(*d.Close) < 0 {
			return model.ErrData
		}
	} else if in.FinalClose != nil {
		if err := d.read(*in.FinalClose, &d.Close); err != nil {
			return err
		}
	} else {
		return ErrLimitPrice
	}
	return nil
}

func (d *LimitDay) read(v model.Value, dst **model.Decimal) error {
	if v.Number == nil {
		return ErrLimitPrice
	}
	if v.Unit != model.UnitCurrency || v.Validate() != nil || v.Number.Sign() < 0 {
		return model.ErrInvalidValue
	}
	if d.Currency != "" && d.Currency != v.Currency {
		return model.ErrInvalidCurrency
	}
	if *dst != nil && (*dst).Cmp(*v.Number) != 0 {
		return model.ErrData
	}
	n := *v.Number
	d.Currency, *dst = v.Currency, &n
	return nil
}

func (r LimitRule) onGrid(price *model.Decimal) bool {
	return price.Sign() > 0 && new(big.Rat).Quo(price.Rat(), r.Tick.Rat()).IsInt()
}

// 实报优先。无独立舍入依据时，非整档计算值不能替代缺失的源端限价。
func (s *LimitSide) resolve(r LimitRule, base *model.Decimal, upper bool) error {
	if base != nil {
		x, err := r.bound(*base, upper)
		if err == nil {
			s.Calculated = &x
		} else if !errors.Is(err, model.ErrInexact) {
			return err
		} else if s.Reported == nil {
			return errors.Join(ErrLimitPrice, err)
		}
	}
	switch {
	case s.Reported != nil:
		if !r.onGrid(s.Reported) {
			return model.ErrData
		}
		s.Price, s.Origin = s.Reported, model.OriginRaw
	case s.Calculated != nil:
		s.Price, s.Origin = s.Calculated, model.OriginDerived
	default:
		return ErrLimitPrice
	}
	return nil
}

func (d *LimitDay) classify() error {
	if err := d.resolveRange(d.Close); err != nil {
		return err
	}
	if d.Status == LimitKnown {
		d.Upper.compare(d.Close, d.High, d.Low)
		d.Lower.compare(d.Close, d.Low, d.High)
	}
	return nil
}

// 只核对当前已知价格与适用档位，不从盘中最后价推定收盘。
func (d *LimitDay) resolveRange(price *model.Decimal) error {
	r := *d.Rule
	if d.Currency != r.Currency {
		return model.ErrInvalidCurrency
	}
	for _, x := range []*model.Decimal{d.Base, d.Open, d.High, d.Low, price} {
		if x != nil && !r.onGrid(x) {
			return model.ErrData
		}
	}
	if r.Unrestricted {
		if d.Upper.Reported != nil && d.Upper.Reported.Sign() != 0 || d.Lower.Reported != nil && d.Lower.Reported.Sign() != 0 {
			return model.ErrData
		}
		d.Status = LimitUnrestricted
		return nil
	}
	if err := d.Upper.resolve(r, d.Base, true); err != nil {
		return err
	}
	if err := d.Lower.resolve(r, d.Base, false); err != nil {
		return err
	}
	top, bottom := d.Upper.Price, d.Lower.Price
	if d.Base != nil && (top.Cmp(*d.Base) <= 0 || bottom.Cmp(*d.Base) > 0 ||
		bottom.Cmp(*d.Base) == 0 && d.Base.Cmp(r.Tick) != 0) {
		return model.ErrData
	}
	if top.Cmp(*bottom) <= 0 ||
		price.Cmp(*top) > 0 || price.Cmp(*bottom) < 0 ||
		d.High != nil && d.High.Cmp(*top) > 0 || d.Low != nil && d.Low.Cmp(*bottom) < 0 {
		return model.ErrData
	}
	d.Status = LimitKnown
	return nil
}

func (s *LimitSide) compare(close, near, far *model.Decimal) {
	hit := s.Price.Cmp(*close) == 0
	s.AtClose = &hit
	if near == nil {
		return
	}
	touched := s.Price.Cmp(*near) == 0
	failed := touched && !hit
	flat := touched && s.Price.Cmp(*far) == 0
	s.Touched, s.Failed, s.Flat = &touched, &failed, &flat
}
