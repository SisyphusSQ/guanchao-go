package derivative

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// OptionChainQuery 按完整标的、品种和实际到期月查询。Expiry 可选，以区分同月多次到期。
// Adjustment 留空表示列出各系列，绝不混配。Depth 为要求的每侧价格档数，零按一档。
// RequireSettlement 指定必须核到合约日结算。未要求时仍返回已有的日表。
type OptionChainQuery struct {
	Venue             model.Venue
	Product           string
	Target            OptionTarget
	ExpiryMonth       string
	Expiry            model.Date `json:",omitempty"`
	Adjustment        string
	Date              model.Date
	AsOf              time.Time
	Depth             int
	RequireSettlement bool
}

// OptionQuery 按目录中的完整期权合约键查询。Depth 和 RequireSettlement 与期权链相同。
type OptionQuery struct {
	Key               Key
	Date              model.Date
	AsOf              time.Time
	Depth             int
	RequireSettlement bool
}

// OptionSummaryQuery 只接收完整系列标识，包含实际到期日和调整标识。
type OptionSummaryQuery struct {
	Series OptionSeries
	Date   model.Date
	AsOf   time.Time
}

// OptionRow 是 T 型报价的一行，Call 和 Put 为空表示该侧未能唯一定位。
// Strike 按数值配对，原始小数位分别见两侧 Spec.Rule.Option.Strike。
type OptionRow struct {
	Series    OptionSeries
	Strike    model.Decimal
	Call, Put *OptionLeg
}

func optionScope(venue model.Venue, grain string, date model.Date) guanchao.Scope {
	s := marketKey{model.MarketCN, venue, model.AssetOption}.scope(grain)
	if date != "" {
		s.Dates = &model.DateRange{Start: date, End: date}
	}
	return s
}

func (q OptionChainQuery) describe() (guanchao.Scope, error) {
	if q.Date.Validate() != nil || q.AsOf.IsZero() || !validMonth(q.ExpiryMonth) || q.Depth < 0 ||
		q.Expiry != "" && (q.Expiry.Validate() != nil || string(q.Expiry)[:7] != q.ExpiryMonth) || strings.TrimSpace(q.Product) == "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !q.Target.validFor(q.Venue) {
		return guanchao.Scope{}, ErrOptionTarget
	}
	return optionScope(q.Venue, "snapshot", q.Date), nil
}

func (q OptionQuery) describe() (guanchao.Scope, error) {
	if q.Date.Validate() != nil || q.AsOf.IsZero() || q.Depth < 0 || q.Key.Validate() != nil || q.Key.ID.Asset != model.AssetOption ||
		q.Key.Kind != Listed || q.Key.ID.Market != model.MarketCN {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return optionScope(q.Key.ID.Venue, "snapshot", q.Date), nil
}

func (q OptionSummaryQuery) describe() (guanchao.Scope, error) {
	if q.Date.Validate() != nil || q.AsOf.IsZero() || !q.Series.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return optionScope(q.Series.Venue, "day", q.Date), nil
}

// 一次查询已固定场所、品种及完整标的。其余维度必须全部进入配对键。
type optionPairKey struct {
	expiry                    model.Date
	month, adjustment, strike string
}

type optionPair struct {
	series      OptionSeries
	strike      model.Decimal
	calls, puts []Specification
}

func (b *Options) pairs(ctx context.Context, q OptionChainQuery, out *model.Result[OptionRow]) ([]*optionPair, error) {
	byKey := make(map[optionPairKey]*optionPair)
	var pairs []*optionPair
	inactive := false
	for _, k := range b.catalog.byMarket[marketKey{model.MarketCN, q.Venue, model.AssetOption}] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if k.Product != q.Product || k.Kind != Listed {
			continue
		}
		c := b.catalog.contracts[k]
		if string(c.Expiry)[:7] != q.ExpiryMonth || q.Expiry != "" && q.Expiry != c.Expiry || !q.Target.matches(c.Underlying) {
			continue
		}
		known, err := c.Published.VisibleAt(q.AsOf)
		if err != nil {
			fail(out, "option.catalog", &ContractError{Key: k, Date: q.Date, Err: err})
			continue
		}
		if !known {
			continue
		}
		if !c.active(q.Date) {
			inactive = true
			continue
		}
		spec, err := b.catalog.spec(c, q.Date, q.AsOf)
		if err == nil && spec.Rule.Option == nil {
			err = ErrRuleMissing
		}
		if err != nil {
			fail(out, "option.terms", &ContractError{Key: k, Date: q.Date, Err: err})
			continue
		}
		t := spec.Rule.Option
		if !q.Target.Equal(t.Target) || q.Adjustment != "" && q.Adjustment != t.Adjustment {
			continue
		}
		// RatString 消掉尾零，原始行权价留在合约规则上。
		key := optionPairKey{c.Expiry, c.Month, t.Adjustment, t.Strike.Rat().RatString()}
		p := byKey[key]
		if p == nil {
			series, _ := spec.OptionSeries()
			p = &optionPair{series: series, strike: t.Strike}
			pairs = append(pairs, p)
			byKey[key] = p
		}
		if t.Right == Call {
			p.calls = append(p.calls, spec)
		} else {
			p.puts = append(p.puts, spec)
		}
	}
	if len(pairs) == 0 && len(out.Failures) == 0 {
		if inactive {
			fail(out, "option.catalog", ErrInactive)
		} else {
			fail(out, "option.catalog", model.ErrNotCovered)
		}
	}
	slices.SortFunc(pairs, func(a, b *optionPair) int {
		return cmp.Or(cmp.Compare(a.series.Expiry, b.series.Expiry), a.strike.Cmp(b.strike),
			cmp.Compare(a.series.Month, b.series.Month), cmp.Compare(a.series.Adjustment, b.series.Adjustment))
	})
	return pairs, nil
}

func compatibleSides(a, b Specification) bool {
	x, y := a.Rule, b.Rule
	return a.LastTrading == b.LastTrading && x.PriceUnit == y.PriceUnit && x.Currency == y.Currency &&
		x.Multiplier.Cmp(y.Multiplier) == 0 && x.MultiplierUnit == y.MultiplierUnit && x.Settlement == y.Settlement && x.Option.Style == y.Option.Style
}

func (p *optionPair) leg(ctx context.Context, b *Options, q OptionQuery, out *model.Result[OptionRow], side OptionRight, matches []Specification) *OptionLeg {
	switch len(matches) {
	case 0:
		optionFailure(out, q, p.series, p.strike, side, nil, ErrOptionSide)
	case 1:
		return readLeg(ctx, b, out, q, matches[0])
	default:
		for _, spec := range matches {
			q.Key = spec.Key
			optionFailure(out, q, p.series, p.strike, side, nil, model.ErrVersionConflict)
		}
	}
	return nil
}

// Chain 在同一系列内以精确数值行权价配对，再按到期日和行权价升序排列。
// 单侧缺失、档位缺失或结算未披露时都保留独立可用的另一侧。
func (b *Options) Chain(ctx context.Context, q OptionChainQuery) (model.Result[OptionRow], error) {
	var out model.Result[OptionRow]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = b.meta(q.Date)
	out.Meta.Origin = model.OriginDerived
	pairs, err := b.pairs(ctx, q, &out)
	if err != nil {
		return model.Result[OptionRow]{}, err
	}
	lookup := OptionQuery{Date: q.Date, AsOf: q.AsOf, Depth: q.Depth, RequireSettlement: q.RequireSettlement}
	for _, p := range pairs {
		if err := ctx.Err(); err != nil {
			return model.Result[OptionRow]{}, err
		}
		if len(p.calls) == 1 && len(p.puts) == 1 && !compatibleSides(p.calls[0], p.puts[0]) {
			for _, spec := range []Specification{p.calls[0], p.puts[0]} {
				request := lookup
				request.Key = spec.Key
				optionFailure(&out, request, p.series, p.strike, spec.Rule.Option.Right, nil, ErrOptionTerms)
			}
			continue
		}
		row := OptionRow{Series: p.series, Strike: p.strike}
		row.Call = p.leg(ctx, b, lookup, &out, Call, p.calls)
		row.Put = p.leg(ctx, b, lookup, &out, Put, p.puts)
		if row.Call != nil || row.Put != nil {
			out.Records = append(out.Records, model.Record[OptionRow]{Value: row})
		}
	}
	if err := ctx.Err(); err != nil {
		return model.Result[OptionRow]{}, err
	}
	if b.excerpt {
		fail(&out, "option.excerpt", ErrReportExcerpt)
	}
	return finish(out)
}
