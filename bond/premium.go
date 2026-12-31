package bond

import (
	"context"
	"errors"
	"math/big"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Premium 保留原始行情和可见条款。BondPerFace 与 Value 按每张面值、货币主单位表示，
// Ratio 是小数比率。字段缺失保留 nil，具体原因见 Result.Failures。
// 即使在转股期外也可计算理论值。能否实际转股不能从溢价率推断。
type Premium struct {
	TermsSource string
	Terms       Conversion
	Quote       *ConvertibleQuote
	Share       *ShareQuote
	BondPerFace *model.Decimal
	Value       *model.Decimal
	Ratio       *model.Decimal
}

func (p Closing) normalized(currency model.Currency) (model.Decimal, error) {
	switch p.State {
	case HaltedClose:
		return model.Decimal{}, ErrSuspended
	case MissingClose:
		return model.Decimal{}, ErrCloseMissing
	case PreliminaryClose:
		return model.Decimal{}, ErrClosePending
	}
	if p.Price.Currency != currency {
		return model.Decimal{}, model.ErrInvalidCurrency
	}
	value, err := p.Price.Convert(model.UnitCurrency, nil)
	if err != nil {
		return model.Decimal{}, err
	}
	return *value.Normalized.Number, nil
}

func display(x *big.Rat, scale int) (*model.Decimal, error) {
	v, err := model.FromRat(x, scale, model.RoundHalfAway)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (p *Premium) bondValue(m *ConvertibleMarket, q ConversionQuery) (*big.Rat, error) {
	quote, err := m.raw(q)
	if err != nil {
		return nil, err
	}
	p.Quote = &quote
	b := p.Terms.Bond
	if p.Terms.TradingPaused {
		return nil, ErrSuspended
	}
	if b.Listing == Stopped || b.Listing == BeforeListing || b.Listing == Delisted {
		return nil, ErrOutsideListing
	}
	raw, err := quote.normalized(b.Currency)
	if err != nil {
		return nil, err
	}
	if quote.Kind != Dirty || quote.Zone != b.Zone {
		return nil, ErrPriceBasis
	}
	result := new(big.Rat).Mul(raw.Rat(), b.Face.Rat())
	result.Quo(result, quote.Face.Rat())
	p.BondPerFace, err = display(result, 8)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ErrOutsideListing 表示该债券在业务日已知不处于挂牌交易期。
var ErrOutsideListing = errors.New("outside convertible listing dates")

func (p *Premium) conversionValue(m *ConvertibleMarket, q ConversionQuery) (*big.Rat, error) {
	if p.Terms.Stock == nil {
		return nil, nil
	} // 条款查询已报告映射缺口。
	row, err := selectClose(m.shares[closeKey[model.InstrumentID]{p.Terms.Stock.Instrument, q.Date}], q)
	if err != nil {
		return nil, err
	}
	row.Closing = row.Closing.clone()
	p.Share = &row
	raw, err := row.normalized(p.Terms.Bond.Currency)
	if err != nil {
		return nil, err
	}
	if row.Basis != stock.Unadjusted {
		return nil, stock.ErrPriceBasis
	}
	if p.Terms.Price == nil || p.Terms.Price.Sign() == 0 {
		return nil, nil
	} // 保留条款层的缺失原因。
	result := new(big.Rat).Quo(p.Terms.Bond.Face.Rat(), p.Terms.Price.Rat())
	result.Mul(result, raw.Rat())
	p.Value, err = display(result, 8)
	if err != nil {
		return nil, err
	}
	if result.Sign() == 0 {
		return nil, ErrZeroValue
	}
	return result, nil
}

// Premium 使用相同的业务日和 AsOf 独立选取两个收盘版本和条款，不沿用其他日期。
// 保持有理数精度直至最终输出，价格保留八位、比率十二位，中点向远离零方向舍入。
// 单边停牌或缺价时保留另一边可核对的结果和失败原因。
func (m *ConvertibleMarket) Premium(ctx context.Context, q ConversionQuery) (model.Result[Premium], error) {
	if m == nil || !q.valid() {
		return model.Result[Premium]{}, model.ErrInvalidRequest
	}
	terms, err := m.terms.Lookup(ctx, q)
	if err != nil && terms.Completeness == "" {
		return model.Result[Premium]{}, err
	}
	result := model.Result[Premium]{Completeness: terms.Completeness, Meta: terms.Meta, Failures: terms.Failures}
	result.Meta.Method = model.MethodCompute
	result.Meta.Source = m.source
	if len(terms.Records) == 0 {
		return result, result.Err()
	}
	p := Premium{TermsSource: terms.Meta.Source, Terms: terms.Records[0].Value}
	fail := func(object string, err error) {
		if err == nil {
			return
		}
		failure := asFailure(err)
		if errors.Is(err, model.ErrInvalidCurrency) || errors.Is(err, stock.ErrPriceBasis) || errors.Is(err, ErrPriceBasis) || errors.Is(err, model.ErrDecimalOverflow) || errors.Is(err, ErrZeroValue) {
			failure = model.NewError(model.ErrData, err)
		}
		result.Failures = append(result.Failures, model.Failure{Instrument: &q.ID, Object: object, Coverage: result.Meta.Coverage, Err: failure})
		result.Completeness = model.Partial
	}
	price, err := p.bondValue(m, q)
	fail("bond.close", err)
	value, err := p.conversionValue(m, q)
	fail("share.close", err)
	if price != nil && value != nil {
		ratio := new(big.Rat).Quo(price, value)
		ratio.Sub(ratio, big.NewRat(1, 1))
		p.Ratio, err = display(ratio, 12)
		fail("premium", err)
	}
	if err := ctx.Err(); err != nil {
		return model.Result[Premium]{}, err
	}
	result.Records = []model.Record[Premium]{{Value: p}}
	return result, result.Err()
}
