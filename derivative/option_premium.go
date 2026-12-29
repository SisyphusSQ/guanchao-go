package derivative

import (
	"errors"
	"fmt"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// PremiumField 明确反解隐波所用的原始价格。不在不同字段间回退。
type PremiumField string

const (
	PremiumLast       PremiumField = "last"       // 快照最新成交价。
	PremiumBid        PremiumField = "bid"        // 买一价。
	PremiumAsk        PremiumField = "ask"        // 卖一价。
	PremiumClose      PremiumField = "close"      // 日收盘价。
	PremiumSettlement PremiumField = "settlement" // 日结算价。
)

// ErrPremiumMissing 表示指定的原始价格未披露，或当时尚不可用。
var ErrPremiumMissing = fmt.Errorf("unavailable option premium: %w", model.ErrNotCovered)

func (r OptionReference) matches(v OptionLeg) error {
	if r.Key != v.Spec.Key || r.Date != v.Date {
		return ErrOptionTerms
	}
	return r.checkRule(v.Spec.Rule)
}

func (v OptionLeg) premium(field PremiumField) (*model.Decimal, error) {
	var price *model.Decimal
	switch field {
	case PremiumLast, PremiumBid, PremiumAsk:
		q := v.Quote
		if q == nil {
			return nil, ErrPremiumMissing
		}
		if err := q.matches(v); err != nil {
			return nil, err
		}
		if q.At.String() == "" || q.Available.Time().Before(q.At.Time()) || q.Available.Time().After(v.AsOf) {
			return nil, errors.Join(ErrPremiumMissing, model.ErrInvalidTime)
		}
		if field == PremiumLast {
			price = q.Last
		} else {
			rows := q.Bids
			if field == PremiumAsk {
				rows = q.Asks
			}
			// 只取实际的一档，不把二档前移。
			if len(rows) > 0 && rows[0].Number == 1 {
				price = rows[0].Price
			}
		}
	case PremiumClose, PremiumSettlement:
		d := v.Daily
		if d == nil {
			return nil, ErrPremiumMissing
		}
		if err := d.matches(v); err != nil {
			return nil, err
		}
		visible, err := d.Published.VisibleAt(v.AsOf)
		if err != nil || !visible {
			return nil, errors.Join(ErrPremiumMissing, err)
		}
		if field == PremiumClose {
			price = d.Close
		} else {
			price = d.Settlement
		}
	default:
		return nil, fmt.Errorf("%w: unknown premium field", ErrPricingInput)
	}
	if price == nil {
		return nil, ErrPremiumMissing
	}
	return price, nil
}
