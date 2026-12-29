package stock

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// TradeDayTerms 是调用方独立确认的可比条件。FullDay 必须覆盖日线统计所含的全部时段。
// Reference 是同口径依据的公开编号。Total 为去重后的应有记录条数，
// 仅当已通过 Expected 核对完整连续段时可留空。
type TradeDayTerms struct {
	FullDay   model.TimeRange
	Reference string
	Total     *int
}

// TradeDelta 的 Difference 为成交汇总减日线，成交量用股，成交额用货币主单位。
type TradeDelta struct {
	Intraday, Daily, Difference model.Decimal
}

// TradeDayComparison 保留两侧来源和对比依据。Amount 为空时不能判定金额相等。
type TradeDayComparison struct {
	Window                   EventWindow
	Grain                    TradeGrain
	Terms                    TradeDayTerms
	TradeSource, DailySource model.Provenance
	DailyVersion             string
	Currency                 model.Currency
	Volume                   TradeDelta
	Amount                   *TradeDelta
	MissingAmounts           int
}

var (
	// ErrTradeDayTerms 表示覆盖、粒度、完成状态或比较依据不满足要求。
	ErrTradeDayTerms = errors.New("incomparable trade and daily coverage")
	// ErrMissingAmount 表示至少一条成交缺少金额，只能核对股数。
	ErrMissingAmount = errors.New("missing reported trade amount")
)

// CompareTradeDay 核对 QueryTrades 和 QueryDaily 返回的完整结果。调用方应确认
// 交易类型、成交计数方式、时段、币种和统计范围可比。差异按实际来源精度返回，不做容差归零。
func CompareTradeDay(trades TradeResult, daily DailyResult, terms TradeDayTerms) (TradeDayComparison, error) {
	fail := func(err error) (TradeDayComparison, error) {
		return TradeDayComparison{}, model.NewError(model.ErrData, errors.Join(ErrTradeDayTerms, err))
	}
	w, t, d := trades.Window, trades.Result, daily.Result
	if _, err := w.scope("trade"); err != nil || !trades.Grain.valid() || !versionName.MatchString(terms.Reference) ||
		!w.Times.Start.Equal(terms.FullDay.Start) || !w.Times.End.Equal(terms.FullDay.End) ||
		t.Meta.Coverage.Times == nil || !w.Times.Start.Equal(t.Meta.Coverage.Times.Start) || !w.Times.End.Equal(t.Meta.Coverage.Times.End) {
		return fail(model.ErrInvalidRequest)
	}
	if err := errors.Join(t.Err(), d.Err()); err != nil {
		return fail(err)
	}
	if len(t.Records) == 0 || len(d.Records) != 1 || len(trades.Conflicts) != 0 || len(trades.SequenceGaps) != 0 ||
		!validExpected(trades.Expected) || terms.Total == nil && trades.Expected == nil ||
		terms.Total != nil && *terms.Total != len(t.Records) {
		return fail(model.ErrNotCovered)
	}
	if e := trades.Expected; e != nil && e.Last-e.First+1 != uint64(len(t.Records)) {
		return fail(ErrSequenceGap)
	}
	rec := d.Records[0]
	bar := rec.Value
	meta := d.Meta
	if rec.Meta != nil {
		meta = *rec.Meta
	}
	volume, amount := bar.Volume.Normalized, bar.Amount.Normalized
	if meta.Origin != model.OriginRaw || meta.Coverage.Dates == nil || !meta.Coverage.Dates.Contains(w.Day) ||
		bar.ID != w.ID || bar.Date != w.Day || bar.Status != Final || bar.Basis != Unadjusted ||
		volume.Unit != model.UnitShare || volume.Number == nil || amount.Unit != model.UnitCurrency || amount.Number == nil ||
		amount.Currency.Validate() != nil {
		return fail(model.ErrInvalidResult)
	}
	terms.Total = copyOf(terms.Total)
	out := TradeDayComparison{Window: w, Grain: trades.Grain, Terms: terms, TradeSource: t.Meta, DailySource: meta,
		DailyVersion: bar.Version, Currency: amount.Currency, Volume: TradeDelta{Daily: *volume.Number}}
	money := TradeDelta{Daily: *amount.Number}
	var prev uint64
	var err error
	for i, r := range t.Records {
		v := r.Value
		m := t.Meta
		if r.Meta != nil {
			m = *r.Meta
		}
		if w.identity(v.Event) != nil || v.Grain != trades.Grain || m.Origin != model.OriginRaw ||
			v.Sequence <= prev || trades.Expected != nil && v.Sequence != trades.Expected.First+uint64(i) ||
			v.Volume.Normalized.Unit != model.UnitShare || v.Volume.Normalized.Number == nil ||
			v.Price.Normalized.Currency != out.Currency {
			return fail(model.ErrInvalidResult)
		}
		prev = v.Sequence
		out.Volume.Intraday, err = out.Volume.Intraday.Add(*v.Volume.Normalized.Number)
		if err != nil {
			return fail(err)
		}
		if v.Amount == nil || v.Amount.Normalized.Number == nil {
			out.MissingAmounts++
			continue
		}
		if v.Amount.Normalized.Unit != model.UnitCurrency || v.Amount.Normalized.Currency != out.Currency {
			return fail(model.ErrUnitMismatch)
		}
		money.Intraday, err = money.Intraday.Add(*v.Amount.Normalized.Number)
		if err != nil {
			return fail(err)
		}
	}
	out.Volume.Difference, err = out.Volume.Intraday.Sub(out.Volume.Daily)
	if err != nil {
		return fail(err)
	}
	if out.MissingAmounts > 0 {
		return out, model.NewError(model.ErrPartial, ErrMissingAmount)
	}
	money.Difference, err = money.Intraday.Sub(money.Daily)
	if err != nil {
		return fail(err)
	}
	out.Amount = &money
	return out, nil
}
