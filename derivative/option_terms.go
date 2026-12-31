package derivative

import (
	"errors"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// OptionRight 表示认购（看涨）或认沽（看跌）。
type OptionRight string

const (
	Call OptionRight = "call"
	Put  OptionRight = "put"
)

// ExerciseStyle 表示行权方式，独立于现金或实物交割。
type ExerciseStyle string

const (
	European ExerciseStyle = "european"
	American ExerciseStyle = "american"
)

// StandardSeries 是已确认的标准系列。调整合约另填能唯一定位调整批次的非空标识。
const StandardSeries = "standard"

var (
	// ErrOptionTarget 表示期权标的的身份、资产或场所不匹配。
	ErrOptionTarget = errors.New("incompatible option underlying")
	// ErrOptionTerms 表示报价绑定了错误的规格，或同一档的两侧合约条件不相容。
	ErrOptionTerms = errors.New("inconsistent option terms")
)

// ETFReference 将基金份额和场内交易路线绑定。可分别由 fund.Candidate.Key 和 Instrument 取得。
type ETFReference struct {
	Share      fund.ShareKey
	Instrument model.InstrumentID
}

// OptionTarget 必须且只能指向一类完整标的。指数使用编制版本，商品期权使用具体期货月份。
type OptionTarget struct {
	ETF    *ETFReference `json:",omitempty"`
	Index  *index.Key    `json:",omitempty"`
	Future *Key          `json:",omitempty"`
}

func copyPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (t OptionTarget) clone() OptionTarget {
	return OptionTarget{ETF: copyPointer(t.ETF), Index: copyPointer(t.Index), Future: copyPointer(t.Future)}
}

// Equal 比较完整标的身份，不按裸代码合并。
func (t OptionTarget) Equal(other OptionTarget) bool {
	return equalPointer(t.ETF, other.ETF) && equalPointer(t.Index, other.Index) && equalPointer(t.Future, other.Future)
}

func equalPointer[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (t OptionTarget) validFor(venue model.Venue) bool {
	switch venue {
	case model.VenueXSHG, model.VenueXSHE:
		e := t.ETF
		return e != nil && t.Index == nil && t.Future == nil && e.Share.Validate() == nil && e.Share.Market == model.MarketCN &&
			e.Instrument.Validate() == nil && e.Instrument.Asset == model.AssetETF && e.Instrument.Venue == venue
	case model.VenueCFFEX:
		return t.Index != nil && t.ETF == nil && t.Future == nil && t.Index.Validate() == nil && t.Index.Market == model.MarketCN
	case model.VenueSHFE, model.VenueINE, model.VenueDCE, model.VenueCZCE, model.VenueGFEX:
		return t.Future != nil && t.ETF == nil && t.Index == nil && t.Future.Validate() == nil && t.Future.ID.Asset == model.AssetFuture &&
			t.Future.ID.Venue == venue && t.Future.Kind == Listed
	}
	return false
}

// 旧目录若还声明了标的 ID，也不能与规则中的详细身份冲突。
func (t OptionTarget) matches(id *model.InstrumentID) bool {
	switch {
	case id == nil:
		return true
	case t.ETF != nil:
		return t.ETF.Instrument == *id
	case t.Future != nil:
		return t.Future.ID == *id
	default:
		return id.Asset == model.AssetIndex && id.Market == t.Index.Market && id.Code == t.Index.Code
	}
}

// OptionTerms 绑定到一个 Rule.Version 和生效区间。Strike 保留原始小数位，
// TradingCode 可另存调整后的交易代码。交割方式、乘数和单位由同版 Rule 给出。
type OptionTerms struct {
	Target      OptionTarget
	Right       OptionRight
	Strike      model.Decimal
	Style       ExerciseStyle
	Adjustment  string
	TradingCode string `json:",omitempty"`
}

func (t OptionTerms) validate(r Rule) error {
	if r.Kind != Listed || r.ID.Asset != model.AssetOption || !t.Target.validFor(r.ID.Venue) {
		return ErrOptionTarget
	}
	if r.Currency != model.CurrencyCNY || t.Target.Index != nil && t.Target.Index.Currency != r.Currency {
		return model.ErrUnitMismatch
	}
	if t.Right != Call && t.Right != Put || t.Style != European && t.Style != American || t.Strike.Sign() <= 0 ||
		strings.TrimSpace(t.Adjustment) == "" || strings.TrimSpace(r.Settlement) == "" {
		return ErrOptionTerms
	}
	return nil
}

// OptionSeries 确定同一调整系列。Month 是挂牌合约月，Expiry 是实际到期日，两者可跨月。
type OptionSeries struct {
	Venue      model.Venue
	Product    string
	Target     OptionTarget
	Month      string
	Expiry     model.Date
	Adjustment string
}

func (s OptionSeries) valid() bool {
	return s.Target.validFor(s.Venue) && strings.TrimSpace(s.Product) != "" && validMonth(s.Month) && s.Expiry.Validate() == nil && strings.TrimSpace(s.Adjustment) != ""
}

func (s OptionSeries) equal(other OptionSeries) bool {
	return s.Venue == other.Venue && s.Product == other.Product && s.Target.Equal(other.Target) && s.Month == other.Month && s.Expiry == other.Expiry && s.Adjustment == other.Adjustment
}

// OptionSeries 按当前规格取得系列，不从简称或本地代码猜认购、认沽和行权价。
func (s Specification) OptionSeries() (OptionSeries, error) {
	if s.Rule == nil || s.Rule.Option == nil {
		return OptionSeries{}, ErrRuleMissing
	}
	t := s.Rule.Option
	return OptionSeries{Venue: s.ID.Venue, Product: s.Product, Target: t.Target.clone(), Month: s.Month, Expiry: s.Expiry, Adjustment: t.Adjustment}, nil
}
