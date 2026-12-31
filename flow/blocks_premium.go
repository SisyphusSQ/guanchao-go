package flow

import (
	"errors"
	"math/big"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// ReferenceKind 是明确指定的原价类型。
type ReferenceKind string

const (
	ReferenceOpen  ReferenceKind = "open"
	ReferenceClose ReferenceKind = "close"
)

// PremiumBase 明确参照哪一天的哪种价格，不推算“前一个交易日”。
type PremiumBase struct {
	Date model.Date
	Kind ReferenceKind
}

// BlockQuote 是独立取得的实际参照。Source 和 Version 仅填公开来源、版本标识。
type BlockQuote struct {
	ID              model.InstrumentID
	Date            model.Date
	Kind            ReferenceKind
	Price           *model.Value
	Basis           stock.PriceBasis
	Status          stock.BarStatus
	Trading         security.TradingStatus
	Published       model.Publication
	Source, Version string
}

// DailyBlockQuote 从已有日线取开盘或收盘原价。发布时间和停牌状态须另行提供。
func DailyBlockQuote(bar stock.DailyBar, kind ReferenceKind, source string, published model.Publication, trading security.TradingStatus) BlockQuote {
	q := BlockQuote{ID: bar.ID, Date: bar.Date, Kind: kind, Basis: bar.Basis, Status: bar.Status,
		Source: source, Version: bar.Version, Published: published, Trading: trading}
	switch kind {
	case ReferenceOpen:
		q.Price = copyValue(&bar.Open.Source)
	case ReferenceClose:
		q.Price = copyValue(&bar.Close.Source)
	}
	return q
}

// BlockBenchmark 分开保留希望取得的参照与实际取得的报价。Quote 留空表示没有报价。
type BlockBenchmark struct {
	Target PremiumBase
	Quote  *BlockQuote
}

// PremiumStatus 单独说明派生比率是否可用，不改变原始交易覆盖状态。
type PremiumStatus string

const (
	PremiumReady            PremiumStatus = "ready"
	TradeUnavailable        PremiumStatus = "trade_unavailable"
	TradePriceMissing       PremiumStatus = "trade_price_missing"
	BenchmarkMissing        PremiumStatus = "benchmark_missing"
	BenchmarkUnpublished    PremiumStatus = "benchmark_unpublished"
	BenchmarkTimeUnknown    PremiumStatus = "benchmark_time_unknown"
	BenchmarkWrongSecurity  PremiumStatus = "benchmark_wrong_security"
	BenchmarkWrongDate      PremiumStatus = "benchmark_wrong_date"
	BenchmarkWrongKind      PremiumStatus = "benchmark_wrong_kind"
	BenchmarkNotFinal       PremiumStatus = "benchmark_not_final"
	BenchmarkZero           PremiumStatus = "benchmark_zero"
	PremiumHalted           PremiumStatus = "halted"
	PremiumBasisMismatch    PremiumStatus = "basis_mismatch"
	PremiumCurrencyMismatch PremiumStatus = "currency_mismatch"
	PremiumInvalid          PremiumStatus = "invalid_price"
	PremiumOverflow         PremiumStatus = "decimal_overflow"
)

// Premium 是本地复算的有符号小数比率。Rate 为空时查 Status。
// Quote 仅在截止时点可见时提供。ReferencePrice 保留每股参照价的原始单位与换算。
type Premium struct {
	Status         PremiumStatus
	Target         *PremiumBase
	Quote          *BlockQuote
	ReferencePrice *model.Conversion
	Rate           *model.Decimal
}

func blocked(s security.TradingStatus) bool {
	return s == security.Halted || s == security.MarketClosed || s == security.ListingInactive
}

// CalculatePremium 计算（成交原价－指定基准价）/指定基准价，正为溢价。
// 使用精确有理数，最终小数比率仅舍入一次到八位，恰好一半时远离零。
func CalculatePremium(b BlockInput, ref BlockBenchmark, asOf time.Time) Premium {
	var p Premium
	if visible, err := b.Published.VisibleAt(asOf); err != nil || !visible {
		return Premium{Status: TradeUnavailable}
	}
	if !validVenue(b.ID.Venue) || b.ID.Validate() != nil || b.ID.Asset != model.AssetStock || b.Date.Validate() != nil || b.Currency.Validate() != nil {
		return Premium{Status: PremiumInvalid}
	}
	if err := checkDisclosureDate(b.Published, b.Date); err != nil {
		if errors.Is(err, model.ErrTimeUncertain) {
			return Premium{Status: TradeUnavailable}
		}
		return Premium{Status: PremiumInvalid}
	}
	price, err := convert(b.Price, b.Currency, false)
	if err != nil {
		return Premium{Status: PremiumInvalid}
	}
	p.Status = p.calculate(b, number(price), ref, asOf)
	return p
}

func (p *Premium) calculate(b BlockInput, price *model.Decimal, ref BlockBenchmark, asOf time.Time) PremiumStatus {
	if ref.Target != (PremiumBase{}) {
		p.Target = &ref.Target
	}
	if blocked(b.Trading) {
		return PremiumHalted
	}
	if price == nil {
		return TradePriceMissing
	}
	if price.Sign() <= 0 {
		return PremiumInvalid
	}
	if ref.Quote == nil {
		return BenchmarkMissing
	}
	q := *ref.Quote
	visible, err := q.Published.VisibleAt(asOf)
	if err != nil {
		return BenchmarkTimeUnknown
	}
	if !visible {
		return BenchmarkUnpublished
	}
	dateErr := checkDisclosureDate(q.Published, q.Date)
	if errors.Is(dateErr, model.ErrTimeUncertain) {
		return BenchmarkTimeUnknown
	}
	q.Price = copyValue(q.Price)
	q.Published.At = copyOf(q.Published.At)
	p.Quote = &q
	switch {
	case q.ID != b.ID:
		return BenchmarkWrongSecurity
	case ref.Target.Date.Validate() != nil || ref.Target.Date > b.Date || q.Date != ref.Target.Date || dateErr != nil:
		return BenchmarkWrongDate
	case q.Kind != ref.Target.Kind || q.Kind != ReferenceOpen && q.Kind != ReferenceClose:
		return BenchmarkWrongKind
	case blocked(q.Trading):
		return PremiumHalted
	case b.Basis != stock.Unadjusted || q.Basis != stock.Unadjusted:
		return PremiumBasisMismatch
	case q.Status != stock.Final:
		return BenchmarkNotFinal
	case q.Price == nil:
		return BenchmarkMissing
	case q.Price.Currency != b.Currency:
		return PremiumCurrencyMismatch
	}
	base, err := convert(q.Price, b.Currency, false)
	if err != nil {
		return PremiumInvalid
	}
	p.ReferencePrice = base
	d := number(base)
	if d == nil {
		return BenchmarkMissing
	}
	if d.Sign() == 0 {
		return BenchmarkZero
	}
	ratio := new(big.Rat).Sub(price.Rat(), d.Rat())
	ratio.Quo(ratio, d.Rat())
	result, err := model.FromRat(ratio, 8, model.RoundHalfAway)
	if err != nil {
		return PremiumOverflow
	}
	p.Rate = &result
	return PremiumReady
}
