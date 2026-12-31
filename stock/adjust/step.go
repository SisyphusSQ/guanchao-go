package adjust

import (
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// RightsBasis 是配股除权的实际股份基数及可知依据。应与 Action.Issued 的股份范围一致。
// 不能直接套用公司所有类别股份总数或可认购比例。
type RightsBasis struct {
	Shares    model.Value
	Reference string
	Published model.Publication
}

// ExDate 记录独立核实的除权日及其对应前收交易日。Previous 可以跨越停牌日。
// Expected 可列出已核实的全部行动种类，同种多项重复列出。缺项时不计算整日倍率。
// Distribution 用于差异化分派或有实发送转数的场合；留空表示已核实股东比例可直接用于除权。
// Rights 仅用于该日有配股的情形。各行动必须基于同一份除权前股份。
type ExDate struct {
	Date         model.Date
	Previous     model.Date         `json:",omitempty"`
	Expected     []equity.Kind      `json:",omitempty"`
	Distribution *DistributionBasis `json:",omitempty"`
	Rights       *RightsBasis       `json:",omitempty"`
}

// Step 保留同日全部实施条款、实际前收价、理论除权参考价和累计因子应乘的倍率。
// 缺依据时不产生 Multiplier，具体影响区间见 Series.Result.Failures。
type Step struct {
	ExDate
	Events         []equity.Event
	PreviousClose  *model.Decimal `json:",omitempty"`
	ReferencePrice *big.Rat       `json:",omitempty"`
	Multiplier     *big.Rat       `json:",omitempty"`
}

func (d ExDate) clone() ExDate {
	d.Expected = slices.Clone(d.Expected)
	d.Distribution = d.Distribution.clone()
	if d.Rights != nil {
		d.Rights = copyOf(d.Rights)
		d.Rights.Shares.Number = copyOf(d.Rights.Shares.Number)
		d.Rights.Published.At = copyOf(d.Rights.Published.At)
	}
	return d
}

func (r *RightsBasis) fraction(a equity.Action) (*big.Rat, error) {
	if r == nil || strings.TrimSpace(r.Reference) == "" || a.Issued == nil || a.Issued.Number == nil {
		return nil, ErrMissingFactor
	}
	base, err := shares(r.Shares)
	if err != nil {
		return nil, err
	}
	return new(big.Rat).Quo(a.Issued.Number.Rat(), base), nil
}

// 在同一原股基数上先合并各项，再计算一次参考价。拆并比例已含原股份。
// R = (P - D + K*r) / (S + B + C + r)，累计乘数为 P / R。
func (s *Step) calculate(currency model.Currency, asOf time.Time) error {
	var missing error
	if s.Distribution != nil {
		ok, err := s.Distribution.Published.VisibleAt(asOf)
		if err != nil || !ok {
			s.Distribution = nil
			missing = errors.Join(ErrMissingFactor, err)
		}
	}
	if s.Rights != nil {
		visible, err := s.Rights.Published.VisibleAt(asOf)
		if err != nil || !visible {
			s.Rights = nil
			missing = errors.Join(missing, ErrMissingFactor, err)
		}
	}
	if missing != nil {
		return missing
	}
	if len(s.Events) == 0 {
		return ErrMissingFactor
	}
	if s.Expected != nil {
		expected := slices.Clone(s.Expected)
		got := make([]equity.Kind, 0, len(s.Events))
		for _, e := range s.Events {
			got = append(got, e.Action.Kind)
		}
		slices.Sort(expected)
		slices.Sort(got)
		if !slices.Equal(expected, got) {
			return ErrMissingFactor
		}
	}
	if s.PreviousClose == nil {
		return ErrQuote
	}
	numerator := s.PreviousClose.Rat()
	split := big.NewRat(1, 1)
	additional := new(big.Rat)
	var hasSplit, hasRights, hasDistribution bool
	for _, e := range s.Events {
		a := e.Action
		if e.Issue != "" || e.PerShare == nil {
			return ErrTerms
		}
		switch a.Kind {
		case equity.CashDividend:
			hasDistribution = true
			if a.Tax != equity.Gross {
				return ErrTerms
			}
			if a.Amount.Currency != currency {
				return errors.Join(ErrTerms, model.ErrInvalidCurrency)
			}
			per, err := s.Distribution.perShare(e)
			if err != nil {
				return err
			}
			numerator.Sub(numerator, per)
		case equity.BonusShares, equity.Capitalization:
			hasDistribution = true
			per, err := s.Distribution.perShare(e)
			if err != nil {
				return err
			}
			additional.Add(additional, per)
		case equity.Split:
			if hasSplit {
				return ErrTerms
			}
			hasSplit = true
			split.Set(e.PerShare)
		case equity.RightsIssue:
			if hasRights {
				return ErrTerms
			}
			hasRights = true
			if e.IssuePrice == nil {
				return ErrMissingFactor
			}
			if e.IssuePrice.Currency != currency {
				return errors.Join(ErrTerms, model.ErrInvalidCurrency)
			}
			ratio, err := s.Rights.fraction(a)
			if err != nil {
				return err
			}
			additional.Add(additional, ratio)
			numerator.Add(numerator, new(big.Rat).Mul(e.IssuePrice.Number.Rat(), ratio))
		default:
			return ErrTerms
		}
	}
	if !hasRights && s.Rights != nil || !hasDistribution && s.Distribution != nil {
		return ErrMissingFactor
	}
	if numerator.Sign() <= 0 {
		return ErrTerms
	}
	s.ReferencePrice = new(big.Rat).Quo(numerator, split.Add(split, additional))
	s.Multiplier = new(big.Rat).Quo(s.PreviousClose.Rat(), s.ReferencePrice)
	return nil
}
