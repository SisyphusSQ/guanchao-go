package stock

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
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
	// ErrMissingAmount 表示明细或同窗汇总缺少金额，只能核对股数。
	ErrMissingAmount = errors.New("missing reported trade amount")
)

// CompareTradeDay 核对 QueryTrades 和 QueryDaily 返回的完整结果。调用方应确认
// 交易类型、成交计数方式、时段、币种和统计范围可比。差异按实际来源精度返回，不做容差归零。
func CompareTradeDay(trades TradeResult, daily DailyResult, terms TradeDayTerms) (TradeDayComparison, error) {
	fail := func(err error) (TradeDayComparison, error) {
		return TradeDayComparison{}, model.NewError(model.ErrData, errors.Join(ErrTradeDayTerms, err))
	}
	d := daily.Result
	if err := d.Err(); err != nil {
		return fail(errors.Join(trades.Result.Err(), err))
	}
	if len(d.Records) != 1 {
		return fail(model.ErrNotCovered)
	}
	rec := d.Records[0]
	bar := rec.Value
	meta := d.Meta
	if rec.Meta != nil {
		meta = *rec.Meta
	}
	if meta.Origin != model.OriginRaw || meta.Coverage.Dates == nil || !meta.Coverage.Dates.Contains(trades.Window.Day) ||
		bar.ID != trades.Window.ID || bar.Date != trades.Window.Day || bar.Amount.Normalized.Number == nil {
		return fail(model.ErrInvalidResult)
	}
	window, err := CompareTradeWindow(trades, TradeSummary{
		ID: bar.ID, Day: bar.Date, Times: terms.FullDay, Grain: trades.Grain,
		Basis: bar.Basis, Status: bar.Status, Reference: terms.Reference, Total: terms.Total,
		Volume: bar.Volume.Normalized, Amount: bar.Amount.Normalized,
	})
	// 仅在同窗核对已算出股数且确认明细缺额时保留结果。
	// 来源的分页失败也可能携带 ErrMissingAmount，此时没有可用的股数对账。
	if err != nil && (window.MissingAmounts == 0 || !errors.Is(err, ErrMissingAmount)) {
		return fail(err)
	}
	terms.Total = copyOf(terms.Total)
	out := TradeDayComparison{Window: window.Window, Grain: window.Grain, Terms: terms,
		TradeSource: window.TradeSource, DailySource: meta, DailyVersion: bar.Version, Currency: window.Currency,
		Volume:         TradeDelta{Intraday: window.Volume.Intraday, Daily: window.Volume.Summary, Difference: window.Volume.Difference},
		MissingAmounts: window.MissingAmounts}
	if a := window.Amount; a != nil {
		out.Amount = &TradeDelta{Intraday: a.Intraday, Daily: a.Summary, Difference: a.Difference}
	}
	return out, err
}
