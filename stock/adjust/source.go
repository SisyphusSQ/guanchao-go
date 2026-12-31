package adjust

import (
	"context"
	"math/big"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (f Factor) multiplier() (*big.Rat, error) {
	if strings.TrimSpace(f.Basis) == "" || strings.TrimSpace(f.Definition) == "" || strings.TrimSpace(f.Version) == "" {
		return nil, ErrFactorBasis
	}
	c, err := f.Value.Convert(model.UnitRatio, nil)
	if err != nil {
		return nil, err
	}
	v := c.Normalized.Number
	if v == nil {
		return nil, ErrMissingFactor
	}
	if v.Sign() <= 0 {
		return nil, model.ErrInvalidValue
	}
	switch f.Convention {
	case Multiply:
		return v.Rat(), nil
	case Divide:
		return new(big.Rat).Inv(v.Rat()), nil
	default:
		return nil, ErrFactorBasis
	}
}

// 来源给出累计因子。某一日的因子缺失只影响对应的价格，基准因子缺失影响全区间。
func (s *Series) fromSource(ctx context.Context, q Query, b *FactorBook) error {
	r, err := b.Factors(ctx, FactorQuery{ID: q.ID, Dates: q.Dates, AsOf: q.AsOf})
	if err != nil && r.Completeness == "" {
		return err
	}
	return s.applyFactors(ctx, q, r)
}

func (s *Series) applyFactors(ctx context.Context, q Query, r model.Result[Factor]) error {
	s.Factors = &r
	values := make(map[model.Date]Factor, len(r.Records))
	problems := make(map[model.Date]error)
	for _, row := range r.Records {
		values[row.Value.Date] = row.Value
	}
	for _, issue := range r.Failures {
		problems[issue.Coverage.Dates.Start] = issue.Err
	}
	factor := func(day model.Date) (*big.Rat, error) {
		if err := problems[day]; err != nil {
			return nil, err
		}
		f, ok := values[day]
		if !ok {
			return nil, ErrMissingFactor
		}
		base := values[s.Anchor]
		if f.Convention != base.Convention || f.Definition != base.Definition || f.Basis != base.Basis {
			return nil, ErrFactorBasis
		}
		return f.multiplier()
	}
	base, err := factor(s.Anchor)
	if err != nil {
		fail(&s.Result, q.ID, q.Dates, "anchor_factor", err)
		return nil
	}
	for i, row := range s.Result.Records {
		if err := ctx.Err(); err != nil {
			return err
		}
		day := row.Value.Raw.Date
		m, err := factor(day)
		if err != nil {
			fail(&s.Result, q.ID, single(day), "factor", err)
			continue
		}
		s.setPrice(q, i, new(big.Rat).Quo(m, base))
	}
	return nil
}
