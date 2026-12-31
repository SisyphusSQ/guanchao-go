package flow

import (
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// BlockDay 标识大宗交易所属证券和交易日，不能单独用作逐笔去重键。
type BlockDay struct {
	ID   model.InstrumentID
	Date model.Date
}

// BlockInput 为一笔来源披露。价格为每股货币值，数量按股或万股，金额为费前成交额。
// TradeID 填实际成交号，Evidence 填原披露中可复核、跨页不变的记录位置，二者可以同时提供。
// 两者都缺失时保留观察行，不计入确定笔数。营业部沿用原文，不从名称识别投资者。
type BlockInput struct {
	ID                      model.InstrumentID
	Date                    model.Date
	TradeID                 string
	Evidence                string
	Published               model.Publication
	Buyer, Seller           string
	Basis                   stock.PriceBasis
	Trading                 security.TradingStatus
	Currency                model.Currency
	Price, Quantity, Amount *model.Value
	Reported                *ReportedPremium
}

// PremiumSign 记录来源对正负号的定义。零值表示未说明。
type PremiumSign string

const (
	PositivePremium  PremiumSign = "positive_premium"  // 正数表示溢价。
	PositiveDiscount PremiumSign = "positive_discount" // 正数表示折价。
)

// ReportedPremium 是实报比率，原单位及符号约定独立保留。未明确参照时 Base 留空。
type ReportedPremium struct {
	Rate model.Value
	Sign PremiumSign
	Base *PremiumBase
}

// BlockQuery 指定截止时点和各交易日的独立参照。未指定参照仍可查原始成交。
type BlockQuery struct {
	BlockRequest
	AsOf       time.Time
	Benchmarks map[BlockDay]BlockBenchmark
}

// BlockTrade 保留原始成交、单位换算、复算值和参照证据。
// ComputedAmount 是成交原价乘股数。Difference 为实报成交额减复算值，均为主币单位。
type BlockTrade struct {
	Raw                        BlockInput
	Price, Quantity, Amount    *model.Conversion
	ComputedAmount, Difference *model.Decimal
	Premium                    Premium
}

// BlockTotal 只在相同证券、交易日、币种内合计有稳定身份且无冲突的成交。
// Unidentified 只计缺少身份依据的观察行。实报与复算分列，Missing 为缺数笔数。
type BlockTotal struct {
	BlockDay
	Currency                         model.Currency
	Count, Unidentified              int
	Quantity, Amount, ComputedAmount Subtotal
}

// BlockReport 逐笔列示可用披露。重复、冲突与无效记录分别保留原始证据。
type BlockReport struct {
	AsOf       time.Time
	Result     model.Result[BlockTrade]
	Totals     []BlockTotal
	Duplicates []model.Record[BlockInput]
	Conflicts  [][]model.Record[BlockInput]
	Invalid    []model.Record[BlockInput]
}

var (
	// ErrBlockCoverage 表示来源只覆盖已知的一部分披露。
	ErrBlockCoverage = errors.New("incomplete block trade coverage")
	// ErrBlockIdentity 表示缺少可核对的逐笔身份。
	ErrBlockIdentity = errors.New("unverified block trade identity")
	// ErrBlockConflict 同身份出现了矛盾的成交信息。
	ErrBlockConflict = errors.New("conflicting block trade records")
)

func (b BlockInput) day() BlockDay { return BlockDay{ID: b.ID, Date: b.Date} }

func (b BlockInput) clone() BlockInput {
	b.Published.At = copyOf(b.Published.At)
	b.Price, b.Quantity, b.Amount = copyValue(b.Price), copyValue(b.Quantity), copyValue(b.Amount)
	if b.Reported != nil {
		b.Reported = copyOf(b.Reported)
		b.Reported.Rate.Number = copyOf(b.Reported.Rate.Number)
		b.Reported.Base = copyOf(b.Reported.Base)
	}
	return b
}

func normalizeBlock(b BlockInput) (BlockTrade, error) {
	out := BlockTrade{Raw: b}
	var err error
	if b.Currency.Validate() != nil {
		return out, model.ErrInvalidCurrency
	}
	if out.Price, err = convert(b.Price, b.Currency, false); err != nil {
		return out, err
	}
	if out.Quantity, err = convert(b.Quantity, "", false); err != nil {
		return out, err
	}
	if out.Amount, err = convert(b.Amount, b.Currency, false); err != nil {
		return out, err
	}
	if b.Reported != nil {
		if _, err := b.Reported.Rate.Convert(model.UnitRatio, nil); err != nil {
			return out, err
		}
	}
	price, qty := number(out.Price), number(out.Quantity)
	if price != nil && price.Sign() == 0 || qty != nil && qty.Sign() == 0 {
		return out, model.ErrInvalidValue
	}
	// 复权报价不能拿来复算实际成交额。源侧金额仍然独立可查。
	if price == nil || qty == nil || b.Basis != stock.Unadjusted {
		return out, nil
	}
	value, err := price.Mul(*qty)
	if err != nil {
		return out, err
	}
	out.ComputedAmount = &value
	if actual := number(out.Amount); actual != nil {
		diff, err := actual.Sub(value)
		if err != nil {
			return out, err
		}
		out.Difference = &diff
	}
	return out, nil
}

func (t *BlockTotal) add(v BlockTrade) error {
	if v.Raw.TradeID == "" && v.Raw.Evidence == "" {
		t.Unidentified++
		return nil
	}
	t.Count++
	if err := t.Quantity.add(number(v.Quantity)); err != nil {
		return err
	}
	if err := t.Amount.add(number(v.Amount)); err != nil {
		return err
	}
	return t.ComputedAmount.add(v.ComputedAmount)
}
