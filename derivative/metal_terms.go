package derivative

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Metal 表示合约所指的金属，不按报价代码的前缀推断。
type Metal string

const (
	Gold     Metal = "gold"     // 黄金。
	Silver   Metal = "silver"   // 白银。
	Platinum Metal = "platinum" // 铂金。
)

// MetalTrade 区分现货实盘、现货即期与现货延期交收。
type MetalTrade string

const (
	PhysicalSpot     MetalTrade = "physical_spot"
	PromptSpot       MetalTrade = "prompt_spot"
	DeferredDelivery MetalTrade = "deferred"
)

// MetalUnit 是自备表格中明确标出的计量单位。手只能表示成交数量。
type MetalUnit string

const (
	Gram     MetalUnit = "克"
	Kilogram MetalUnit = "千克"
	MetalLot MetalUnit = "手"
)

// MetalBarSpec 表示一种可交割锭。成色下限用百分数原值，例如 99.99。
// Alternative 标记替代交割品，不能用替代锭的成色或重量解释报价和每手数量。
type MetalBarSpec struct {
	Weight      model.Decimal
	Unit        MetalUnit
	MinPurity   model.Decimal
	Alternative bool
}

// MetalTerms 是一版贵金属规则的专有字段。MinPurity 对应基准交割品。
// 交易单位仍用 Rule.Multiplier 和 MultiplierUnit，交割方式与时间见 Rule.Settlement。
type MetalTerms struct {
	Metal     Metal
	Trade     MetalTrade
	MinPurity model.Decimal
	Delivery  []MetalBarSpec
}

var (
	// ErrMetalWeight 表示无法确认报价、成交或交割所用的重量单位。
	ErrMetalWeight = fmt.Errorf("unknown metal weight unit: %w", model.ErrInvalidUnit)
	// ErrMetalBasis 表示价格基准不一致，例如现货与延期或不同成色。
	ErrMetalBasis = fmt.Errorf("incompatible metal price basis: %w", model.ErrUnitMismatch)
)

func (u MetalUnit) weight() bool {
	return u == Gram || u == Kilogram
}

func (m MetalTerms) validate(r Rule) error {
	if r.ID.Asset != model.AssetMetal || strings.TrimSpace(r.Settlement) == "" ||
		m.Metal != Gold && m.Metal != Silver && m.Metal != Platinum {
		return model.ErrInvalidRequest
	}
	switch m.Trade {
	case PhysicalSpot, PromptSpot:
		if r.Kind != Spot {
			return ErrMetalBasis
		}
	case DeferredDelivery:
		if r.Kind != Deferred {
			return ErrMetalBasis
		}
	default:
		return model.ErrInvalidRequest
	}
	base := false
	for _, bar := range m.Delivery {
		if !bar.Unit.weight() {
			return ErrMetalWeight
		}
		if bar.Weight.Sign() <= 0 || bar.MinPurity.Sign() <= 0 || bar.MinPurity.Cmp(model.DecimalFromInt(100)) > 0 {
			return model.ErrInvalidValue
		}
		if !bar.Alternative {
			if m.MinPurity.Cmp(bar.MinPurity) != 0 {
				return ErrMetalBasis
			}
			base = true
		}
	}
	if !base {
		return model.ErrInvalidRequest
	}
	return nil
}

func (u MetalUnit) grams(n model.Decimal) (model.Decimal, error) {
	switch u {
	case Gram:
		return n, nil
	case Kilogram:
		return n.Mul(model.DecimalFromInt(1000))
	default:
		return model.Decimal{}, ErrMetalWeight
	}
}

// 每手克数只取交易单位。该方法只对上金所已核实的自有格式做单位解释。
func (r Rule) gramsPerLot() (model.Decimal, error) {
	unit, ok := strings.CutSuffix(r.MultiplierUnit, "/手")
	if !ok {
		return model.Decimal{}, ErrMetalWeight
	}
	return MetalUnit(unit).grams(r.Multiplier)
}

// MetalPrices 原样表示一组同币种、同重量的价格，缺少任何一项均用 nil 表示。
type MetalPrices struct {
	Open, High, Low, Close, Settlement *model.Decimal
}

// 不用浮点数或静默舍入。每克原值也独立复制，避免归一化字段影响原价。
func (p MetalPrices) perGram(unit MetalUnit) (MetalPrices, error) {
	if !unit.weight() {
		return MetalPrices{}, ErrMetalWeight
	}
	for _, field := range []**model.Decimal{&p.Open, &p.High, &p.Low, &p.Close, &p.Settlement} {
		if *field == nil {
			continue
		}
		v := **field
		if unit == Kilogram {
			per, err := v.Quo(model.DecimalFromInt(1000), min(v.Scale()+3, model.MaxDecimalScale), model.RoundExact)
			if err != nil {
				return MetalPrices{}, err
			}
			v = per
		}
		*field = &v
	}
	return p, nil
}

// 多种交割锭可按不同顺序列示。
func sameDelivery(left, right []MetalBarSpec) bool {
	if len(left) != len(right) {
		return false
	}
	remaining := slices.Clone(right)
	for _, a := range left {
		i := slices.IndexFunc(remaining, func(b MetalBarSpec) bool {
			return a.Unit == b.Unit && a.Weight.Cmp(b.Weight) == 0 && a.MinPurity.Cmp(b.MinPurity) == 0 && a.Alternative == b.Alternative
		})
		if i < 0 {
			return false
		}
		remaining = slices.Delete(remaining, i, i+1)
	}
	return true
}

// CloseDifference 返回本条原始收盘减去 earlier 的原始收盘。必须是同一合约、场次、币种、
// 重量、成色、交割口径。每手数量变化不影响同一重量下的原报价。
func (b MetalBar) CloseDifference(earlier MetalBar) (model.Decimal, error) {
	if b.State != MetalTraded || earlier.State != MetalTraded || b.Quote == nil || earlier.Quote == nil || b.Quote.Prices.Close == nil || earlier.Quote.Prices.Close == nil {
		return model.Decimal{}, ErrMetalQuote
	}
	a, r := b.Spec.Rule, earlier.Spec.Rule
	if b.Spec.Key != earlier.Spec.Key || b.Session != earlier.Session || a == nil || r == nil || a.Metal == nil || r.Metal == nil ||
		b.Quote.Currency != earlier.Quote.Currency || b.Quote.PriceWeight != earlier.Quote.PriceWeight ||
		a.PriceUnit != r.PriceUnit || a.Currency != r.Currency || a.Settlement != r.Settlement ||
		a.Metal.Metal != r.Metal.Metal || a.Metal.Trade != r.Metal.Trade || a.Metal.MinPurity.Cmp(r.Metal.MinPurity) != 0 ||
		!sameDelivery(a.Metal.Delivery, r.Metal.Delivery) {
		return model.Decimal{}, ErrMetalBasis
	}
	return b.Quote.Prices.Close.Sub(*earlier.Quote.Prices.Close)
}
