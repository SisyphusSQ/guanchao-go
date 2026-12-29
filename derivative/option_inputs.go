package derivative

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/model"
)

func annualRate(value *model.Value) (float64, error) {
	if value == nil || value.Number == nil {
		return 0, fmt.Errorf("%w: missing annual rate or volatility", ErrPricingInput)
	}
	converted, err := value.Convert(model.UnitRatio, nil)
	if err != nil {
		return 0, errors.Join(ErrPricingInput, err)
	}
	ratio, _ := converted.Normalized.Number.Rat().Float64()
	return ratio, nil
}

func expiryYears(v OptionLeg, expiry model.Instant) (float64, error) {
	if v.AsOf.IsZero() || expiry.String() == "" {
		return 0, model.ErrInvalidTime
	}
	date, err := model.DateAt(expiry.Time(), "Asia/Shanghai")
	if err != nil || date != v.Spec.Expiry {
		return 0, model.ErrInvalidTime
	}
	left := expiry.Time().Sub(v.AsOf)
	if left <= 0 {
		return 0, ErrOptionExpired
	}
	if !v.AsOf.Add(left).Equal(expiry.Time()) {
		return 0, model.ErrInvalidTime
	}
	return left.Seconds() / (365 * 24 * 60 * 60), nil
}

func (v OptionLeg) pricingTerms() error {
	s := v.Spec
	if s.Rule == nil || s.Rule.Option == nil {
		return ErrRuleMissing
	}
	if s.Rule.Key != s.Key || s.validate() != nil || s.Rule.validate() != nil || !s.Rule.Option.Target.matches(s.Underlying) {
		return ErrOptionTerms
	}
	if v.Date.Validate() != nil || !s.active(v.Date) || !s.Rule.Valid.Contains(v.Date) {
		return ErrInactive
	}
	for _, p := range []model.Publication{s.Published, s.Rule.Published} {
		known, err := p.VisibleAt(v.AsOf)
		if err != nil {
			return err
		}
		if !known {
			return model.ErrNotCovered
		}
	}
	// 防止用历史合约快照越过规格变更日。夜盘可早于场次所属的交易日。
	local, err := model.DateAt(v.AsOf, "Asia/Shanghai")
	if err != nil {
		return err
	}
	if local < v.Date {
		if v.TradingTime == nil || v.TradingTime.TradingDay != v.Date || v.TradingTime.At.String() == "" || v.TradingTime.At.Time().After(v.AsOf) {
			return model.ErrInvalidTime
		}
	} else if !s.Rule.Valid.Contains(local) {
		return ErrOptionTerms
	}
	return nil
}

func (u *UnderlyingPrice) validate(rule *Rule, asOf time.Time) error {
	switch {
	case u == nil || u.Price.Sign() <= 0 || strings.TrimSpace(u.Reference) == "":
		return ErrUnderlyingPrice
	case !u.Target.Equal(rule.Option.Target):
		return errors.Join(ErrUnderlyingPrice, ErrOptionTarget)
	case u.PriceUnit != rule.PriceUnit:
		return errors.Join(ErrUnderlyingPrice, model.ErrUnitMismatch)
	case u.At.String() == "" || u.Available.String() == "" || u.Available.Time().Before(u.At.Time()) || u.Available.Time().After(asOf):
		return errors.Join(ErrUnderlyingPrice, model.ErrInvalidTime)
	}
	return nil
}

// model.Value 使用有限十进制，转换到模型前先核对单位、时点及规则。
// Black-76 已有远期持有成本，不能再次输入股息率。
func pricingParams(v OptionLeg, in PricingInputs) (blackParams, error) {
	years, err := expiryYears(v, in.ExpiryAt)
	if err != nil {
		return blackParams{}, err
	}
	if err := v.pricingTerms(); err != nil {
		return blackParams{}, errors.Join(ErrPricingInput, err)
	}
	rule := v.Spec.Rule
	t := rule.Option
	if t.Style != European || (t.Target.Future != nil && in.Model != Black76) ||
		(t.Target.Future == nil && in.Model != BlackScholesMerton) {
		return blackParams{}, ErrPricingModel
	}
	if err := in.Underlying.validate(rule, v.AsOf); err != nil {
		return blackParams{}, err
	}
	if in.KnownAt.String() == "" || in.KnownAt.Time().After(v.AsOf) {
		return blackParams{}, errors.Join(ErrPricingInput, model.ErrInvalidTime)
	}
	if (in.Volatility == nil) == (in.Implied == nil) {
		return blackParams{}, fmt.Errorf("%w: supply either volatility or a premium field", ErrPricingInput)
	}
	rate, err := annualRate(in.Rate)
	if err != nil {
		return blackParams{}, fmt.Errorf("interest rate: %w", err)
	}
	yield := rate
	if in.Model == BlackScholesMerton {
		yield, err = annualRate(in.DividendYield)
		if err != nil {
			return blackParams{}, fmt.Errorf("dividend yield: %w", err)
		}
	} else if in.DividendYield != nil {
		return blackParams{}, fmt.Errorf("%w: unexpected dividend yield on futures", ErrPricingInput)
	}
	return newBlackParams(in.Model, t.Right, in.Underlying.Price, t.Strike, years, rate, yield)
}
