package model

import (
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"
)

// Currency 是三位大写字母币种代码。SDK 不推断币种或执行换汇。
type Currency string

const (
	// CurrencyCNY 表示人民币。
	CurrencyCNY Currency = "CNY"
	// CurrencyUSD 表示美元。
	CurrencyUSD Currency = "USD"
	// CurrencyHKD 表示港元。
	CurrencyHKD Currency = "HKD"
)

// Unit 表示数值所用的计量单位。
type Unit string

const (
	// UnitCurrency 表示一个货币主单位，例如人民币元。
	UnitCurrency Unit = "currency"
	// UnitCent 表示货币主单位的百分之一，不表示该币种的最小流通单位。
	UnitCent Unit = "cent"
	// UnitThousand 表示一千个货币主单位，例如人民币千元。
	UnitThousand Unit = "thousand_currency"
	// UnitTenThousand 表示一万个货币主单位，例如人民币万元。
	UnitTenThousand Unit = "ten_thousand_currency"
	// UnitHundredMillion 表示一亿个货币主单位，例如人民币亿元。
	UnitHundredMillion Unit = "hundred_million_currency"
	// UnitTrillion 表示万亿个货币主单位，例如人民币万亿元。
	UnitTrillion Unit = "trillion_currency"
	// UnitPerson 表示人数，与股数及份额分开。
	UnitPerson Unit = "person"
	// UnitTenThousandPeople 表示万人。
	UnitTenThousandPeople Unit = "ten_thousand_people"
	// UnitIndexPoint 是指数点位，基期由各指标声明。
	UnitIndexPoint Unit = "index_point"
	// UnitPercentagePoint 是两个百分值之间的差，不能直接当作增速。
	UnitPercentagePoint Unit = "percentage_point"
	// UnitRatio 表示小数比率，1 表示整体。
	UnitRatio Unit = "ratio"
	// UnitPercent 表示百分值，1 等于 0.01 比率。
	UnitPercent Unit = "percent"
	// UnitBasisPoint 表示基点，1 等于 0.0001 比率。
	UnitBasisPoint Unit = "basis_point"
	// UnitLot 表示手，每手数量由具体证券规格给出。
	UnitLot Unit = "lot"
	// UnitShare 表示股。
	UnitShare Unit = "share"
	// UnitTenThousandShares 表示万股，无币种。
	UnitTenThousandShares Unit = "ten_thousand_shares"
	// UnitFundShare 表示基金份额。
	UnitFundShare Unit = "fund_share"
	// UnitTenThousandFundShares 表示一万份基金份额，与万股分开。
	UnitTenThousandFundShares Unit = "ten_thousand_fund_shares"
	// UnitPiece 表示按张计数的证券，例如债券。
	UnitPiece Unit = "piece"
	// UnitContract 表示合约张数，对应的标的数量由合约乘数给出。
	UnitContract Unit = "contract"
)

// MissingKind 区分来源缺数的原因。数值存在时使用空字符串。
type MissingKind string

const (
	// MissingEmpty 表示原字段为空或只有空白。
	MissingEmpty MissingKind = "empty"
	// MissingPlaceholder 表示原字段是来源明示的缺失占位符。
	MissingPlaceholder MissingKind = "placeholder"
)

var (
	// ErrInvalidUnit 表示单位未指定或无法识别。
	ErrInvalidUnit = errors.New("invalid unit")
	// ErrInvalidCurrency 表示货币值未正确指定币种，或非货币值带有币种。
	ErrInvalidCurrency = errors.New("invalid currency for this unit")
	// ErrInvalidValue 表示数字与缺失原因矛盾或均未提供。
	ErrInvalidValue = errors.New("inconsistent number and missing reason")
	// ErrUnitMismatch 表示两种单位或给定规格不相容。
	ErrUnitMismatch = errors.New("incompatible units")
	// ErrMissingMultiplier 表示缺少有效的每手数量或合约乘数。
	ErrMissingMultiplier = errors.New("positive quantity multiplier required")
)

// Value 是附带单位、币种和缺失原因的数值。真实零用指向 0 的 Number 表达。
// 缺数时 Number 为 nil，且 Missing 明确区分空字段和占位符。
type Value struct {
	Number   *Decimal    `json:"number"`
	Unit     Unit        `json:"unit"`
	Currency Currency    `json:"currency,omitempty"`
	Missing  MissingKind `json:"missing,omitempty"`
}

// ParseValue 解析去除首尾空白的来源字段。占位符由适配器按来源规则显式指定。
// UnitPercent 可带一个百分号，例如 "2.5%" 对应小数比率 0.025。
func ParseValue(raw string, unit Unit, currency Currency, placeholders ...string) (Value, error) {
	v := Value{Unit: unit, Currency: currency}
	text := strings.TrimSpace(raw)
	switch {
	case text == "":
		v.Missing = MissingEmpty
	case slices.Contains(placeholders, text):
		v.Missing = MissingPlaceholder
	default:
		if unit == UnitPercent {
			text = strings.TrimSuffix(text, "%")
		}
		n, err := ParseDecimal(text)
		if err != nil {
			return Value{}, err
		}
		v.Number = &n
	}
	if err := v.Validate(); err != nil {
		return Value{}, err
	}
	return v, nil
}

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// Validate 检查币种代码是否为三个大写字母。代码格式不能证明某一币种正在流通。
func (c Currency) Validate() error {
	if !currencyCode.MatchString(string(c)) {
		return ErrInvalidCurrency
	}
	return nil
}

// Validate 检查单位与币种是否匹配，以及数字和缺失原因是否互斥。
func (v Value) Validate() error {
	group, _ := v.Unit.definition()
	switch {
	case group == "":
		return ErrInvalidUnit
	case group == UnitCurrency && v.Currency.Validate() != nil:
		return ErrInvalidCurrency
	case group != UnitCurrency && v.Currency != "":
		return ErrInvalidCurrency
	case v.Number != nil && v.Missing != "":
		return ErrInvalidValue
	case v.Number == nil && v.Missing != MissingEmpty && v.Missing != MissingPlaceholder:
		return ErrInvalidValue
	}
	return nil
}

// definition 返回同类单位的代表和相对它的十进制指数。手数和合约需要额外规格。
func (u Unit) definition() (Unit, int) {
	switch u {
	case UnitCurrency, UnitRatio, UnitPerson, UnitIndexPoint, UnitPercentagePoint:
		return u, 0
	case UnitCent:
		return UnitCurrency, -2
	case UnitThousand:
		return UnitCurrency, 3
	case UnitTenThousand:
		return UnitCurrency, 4
	case UnitHundredMillion:
		return UnitCurrency, 8
	case UnitTrillion:
		return UnitCurrency, 12
	case UnitTenThousandPeople:
		return UnitPerson, 4
	case UnitPercent:
		return UnitRatio, -2
	case UnitBasisPoint:
		return UnitRatio, -4
	case UnitShare, UnitFundShare:
		return u, 0
	case UnitTenThousandFundShares:
		return UnitFundShare, 4
	case UnitTenThousandShares:
		return UnitShare, 4
	case UnitLot, UnitPiece, UnitContract:
		return UnitLot, 0
	default:
		return "", 0
	}
}

type wireValue Value

// MarshalJSON 拒绝矛盾的缺失状态，缺失数字编码为 null。
func (v Value) MarshalJSON() ([]byte, error) {
	if err := v.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(wireValue(v))
}

// UnmarshalJSON 校验后整体替换，避免沿用上一条记录的币种或缺失原因。
func (v *Value) UnmarshalJSON(data []byte) error {
	var decoded wireValue
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if err := Value(decoded).Validate(); err != nil {
		return err
	}
	*v = Value(decoded)
	return nil
}

// QuantitySpec 明确一个 Per 对应多少个 Unit。例如每手 200 股，
// Per 为 UnitLot，Unit 为 UnitShare，Multiplier 为 DecimalFromInt(200)。
type QuantitySpec struct {
	Per        Unit    `json:"per"`
	Unit       Unit    `json:"unit"`
	Multiplier Decimal `json:"multiplier"`
}

// Conversion 保留换算前后的数值、单位与实际采用的数量规格。
type Conversion struct {
	Source     Value         `json:"source"`
	Normalized Value         `json:"normalized"`
	Spec       *QuantitySpec `json:"spec,omitempty"`
}

// Validate 按原始值和实际使用的数量规格复核换算记录，供消费外部适配器的结果时使用。
// 归一值可有不同的末尾零。不得换币、改变缺失原因、补零或使用未经声明的倍率。
func (c Conversion) Validate() error {
	got := c.Normalized
	if err := got.Validate(); err != nil {
		return err
	}
	want, err := c.Source.Convert(got.Unit, c.Spec)
	if err != nil {
		return err
	}
	if want.Normalized.Currency != got.Currency || c.Spec != nil && want.Spec == nil {
		return ErrUnitMismatch
	}
	if want.Normalized.Missing != got.Missing || got.Number != nil && got.Number.Cmp(*want.Normalized.Number) != 0 {
		return ErrInvalidValue
	}
	return nil
}

// Convert 在同一币种、同一比例体系或明确的数量规格内精确换算。
// 金额、比例、人数、股数和基金份额的十进制换算无需 spec。手和合约需要正乘数。无限循环小数返回 ErrInexact。
func (v Value) Convert(to Unit, spec *QuantitySpec) (Conversion, error) {
	if err := v.Validate(); err != nil {
		return Conversion{}, err
	}
	group, fromPower := v.Unit.definition()
	toGroup, toPower := to.definition()
	if toGroup == "" {
		return Conversion{}, ErrInvalidUnit
	}
	// 每手或合约对应实际股数或份数。万股和万份要先换到基本单位。
	if (v.Unit == UnitShare || v.Unit == UnitFundShare) && toGroup == UnitLot ||
		(to == UnitShare || to == UnitFundShare) && group == UnitLot {
		group, toGroup = UnitLot, UnitLot
	}
	if group != toGroup {
		return Conversion{}, ErrUnitMismatch
	}
	c := Conversion{Source: v, Normalized: v}
	if v.Number != nil {
		// 调用方可能复用原来的数字变量，换算记录须保留当时的值。
		source := *v.Number
		c.Source.Number = &source
	}
	if v.Unit == to {
		// 即使单位相同，修改归一值也不能改变原始记录或调用方的输入。
		if v.Number != nil {
			normalized := *v.Number
			c.Normalized.Number = &normalized
		}
		return c, nil
	}
	c.Normalized.Unit = to
	var factor *big.Rat
	shift := fromPower - toPower
	if group == UnitLot {
		ratio, err := quantityFactor(v.Unit, to, spec)
		if err != nil {
			return Conversion{}, err
		}
		factor = ratio
		applied := *spec
		c.Spec = &applied
	} else {
		factor = new(big.Rat).SetFrac(powerOfTen(max(shift, 0)), powerOfTen(max(-shift, 0)))
	}
	if v.Number == nil {
		return c, nil
	}

	result := new(big.Rat).Mul(v.Number.Rat(), factor)
	scale := max(v.Number.Scale()-shift, 0)
	if group == UnitLot {
		var exact bool
		scale, exact = result.FloatPrec()
		if !exact {
			return Conversion{}, ErrInexact
		}
	}
	n, err := FromRat(result, scale, RoundExact)
	if err != nil {
		return Conversion{}, err
	}
	c.Normalized.Number = &n
	return c, nil
}

func quantityFactor(from, to Unit, spec *QuantitySpec) (*big.Rat, error) {
	// 只支持每手数量或每张合约对应的标的数量，不在股、份、张之间直接换算。
	per, unit := from, to
	if to == UnitLot || (to == UnitContract && from != UnitLot) {
		per, unit = to, from
	}
	if per != UnitLot && per != UnitContract {
		return nil, ErrUnitMismatch
	}
	if spec == nil || spec.Multiplier.Sign() <= 0 {
		return nil, ErrMissingMultiplier
	}
	if spec.Per != per || spec.Unit != unit {
		return nil, ErrUnitMismatch
	}
	ratio := spec.Multiplier.Rat()
	if from != per {
		ratio.Inv(ratio)
	}
	return ratio, nil
}
