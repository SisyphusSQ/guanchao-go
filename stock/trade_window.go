package stock

import "github.com/SisyphusSQ/guanchao-go/v2/model"

// TradeSummary 是独立取得的同窗汇总。Volume 用股，Amount 用货币主单位。
// 汇总未提供金额时，Amount 仍须写明币种、单位和缺失原因。
// Reference 标识核对依据，Total 是独立统计的分笔条数或逐笔条数。
// 仅当 QueryTrades 已校验来源承诺的连续编号时，才可不填 Total。
type TradeSummary struct {
	ID             model.InstrumentID
	Day            model.Date
	Times          model.TimeRange
	Grain          TradeGrain
	Basis          PriceBasis
	Status         BarStatus
	Reference      string
	Total          *int
	Volume, Amount model.Value
}

// TradeWindowDelta 的 Difference 为明细之和减去同窗汇总原值。
type TradeWindowDelta struct {
	Intraday, Summary, Difference model.Decimal
}

// TradeWindowComparison 保留时间范围、独立依据和去重后的记录数。
// Total 为独立条数，Expected 为已核对的连续序号段，至少有一项。
// 明细或汇总缺额时只能核对股数，Amount 为空。
type TradeWindowComparison struct {
	Window               EventWindow
	Grain                TradeGrain
	TradeSource          model.Provenance
	Reference            string
	Total                *int
	Expected             *SequenceRange
	Records              int
	Currency             model.Currency
	Volume               TradeWindowDelta
	Amount               *TradeWindowDelta
	MissingAmounts       int
	SummaryAmountMissing model.MissingKind
}

// CompareTradeWindow 比较同一证券、同日、相同区间的成交明细和已完成汇总。
// 调用方须独立核定汇总的边界、交易类型、计数方式及出处。不可用明细自身
// 计算 Total 或汇总输入。量额差异按原精度返回，不能据此断言全天覆盖。
func CompareTradeWindow(trades TradeResult, summary TradeSummary) (TradeWindowComparison, error) {
	fail := func(err error) (TradeWindowComparison, error) {
		return TradeWindowComparison{}, model.NewError(model.ErrData, err)
	}
	w, t := trades.Window, trades.Result
	if _, err := w.scope("trade"); err != nil || !trades.Grain.valid() || !versionName.MatchString(summary.Reference) ||
		w.ID != summary.ID || w.Day != summary.Day || trades.Grain != summary.Grain ||
		!w.Times.Start.Equal(summary.Times.Start) || !w.Times.End.Equal(summary.Times.End) ||
		t.Meta.Coverage.Times == nil || !w.Times.Start.Equal(t.Meta.Coverage.Times.Start) || !w.Times.End.Equal(t.Meta.Coverage.Times.End) {
		return fail(model.ErrInvalidRequest)
	}
	if err := t.Err(); err != nil {
		return fail(err)
	}
	if len(t.Records) == 0 || len(trades.Conflicts) != 0 || len(trades.SequenceGaps) != 0 ||
		!validExpected(trades.Expected) || summary.Total == nil && trades.Expected == nil ||
		summary.Total != nil && *summary.Total != len(t.Records) {
		return fail(model.ErrNotCovered)
	}
	if e := trades.Expected; e != nil && e.Last-e.First+1 != uint64(len(t.Records)) {
		return fail(ErrSequenceGap)
	}
	volume, amount := summary.Volume, summary.Amount
	if summary.Status != Final || summary.Basis != Unadjusted ||
		volume.Unit != model.UnitShare || volume.Number == nil || volume.Validate() != nil || volume.Number.Sign() < 0 ||
		amount.Unit != model.UnitCurrency || amount.Validate() != nil || amount.Number != nil && amount.Number.Sign() < 0 {
		return fail(model.ErrInvalidResult)
	}
	out := TradeWindowComparison{Window: w, Grain: trades.Grain, TradeSource: t.Meta, Reference: summary.Reference,
		Total: copyOf(summary.Total), Expected: copyOf(trades.Expected),
		Records: len(t.Records), Currency: amount.Currency, Volume: TradeWindowDelta{Summary: *volume.Number}}
	var money TradeWindowDelta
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
	out.Volume.Difference, err = out.Volume.Intraday.Sub(out.Volume.Summary)
	if err != nil {
		return fail(err)
	}
	if out.MissingAmounts > 0 || amount.Number == nil {
		out.SummaryAmountMissing = amount.Missing
		return out, model.NewError(model.ErrPartial, ErrMissingAmount)
	}
	money.Summary = *amount.Number
	money.Difference, err = money.Intraday.Sub(money.Summary)
	if err != nil {
		return fail(err)
	}
	out.Amount = &money
	return out, nil
}
