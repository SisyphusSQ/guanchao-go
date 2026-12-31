package adjust

import (
	"math/big"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// DistributionBasis 是除权参考价采用的独立总股本和实际参与分派的股本。
// 只用于同一方案版本的现金、送股和转增，按公告规定逐项折算到总股本每股，
// Scale 和 Rounding 仅用于这些条款，不改变原始股东权益或最终价格的舍入规则。
type DistributionBasis struct {
	PlanID, Version string
	Total, Eligible model.Value
	Scale           int
	Rounding        model.Rounding
	// IssuedRounding 只按公告比例核对实发总数与参与股本能否相符，最终一律用实发整股。
	IssuedRounding model.Rounding
	Reference      string
	Published      model.Publication
}

func (b *DistributionBasis) clone() *DistributionBasis {
	if b == nil {
		return nil
	}
	v := *b
	v.Total.Number = copyOf(b.Total.Number)
	v.Eligible.Number = copyOf(b.Eligible.Number)
	v.Published.At = copyOf(b.Published.At)
	return &v
}

func shares(v model.Value) (*big.Rat, error) {
	c, err := v.Convert(model.UnitShare, nil)
	if err != nil {
		return nil, err
	}
	n := c.Normalized.Number
	if n == nil || n.Sign() <= 0 || !n.Rat().IsInt() {
		return nil, ErrTerms
	}
	return n.Rat(), nil
}

func (b *DistributionBasis) perShare(e equity.Event) (*big.Rat, error) {
	if b == nil {
		// 实发总数不能自行代入未确认分母的股东实得比例。
		if e.Action.Issued != nil {
			return nil, ErrMissingFactor
		}
		return e.PerShare, nil
	}
	if b.PlanID != e.PlanID || b.Version != e.Version || strings.TrimSpace(b.Reference) == "" {
		return nil, ErrTerms
	}
	total, err := shares(b.Total)
	if err != nil {
		return nil, err
	}
	eligible, err := shares(b.Eligible)
	if err != nil {
		return nil, err
	}
	if eligible.Cmp(total) > 0 {
		return nil, ErrTerms
	}
	amount := new(big.Rat).Mul(e.PerShare, eligible)
	if issued := e.Action.Issued; issued != nil {
		n, err := shares(*issued)
		if err != nil {
			return nil, err
		}
		expected, err := model.FromRat(amount, 0, b.IssuedRounding)
		if err != nil || expected.Rat().Cmp(n) != 0 {
			return nil, ErrTerms
		}
		amount = n
	} else if e.Action.Kind != equity.CashDividend && !amount.IsInt() {
		return nil, ErrMissingFactor
	}
	per, err := model.FromRat(amount.Quo(amount, total), b.Scale, b.Rounding)
	if err != nil {
		return nil, err
	}
	if per.Sign() <= 0 {
		return nil, ErrTerms
	}
	return per.Rat(), nil
}
