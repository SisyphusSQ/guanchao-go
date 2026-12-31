package stock_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestCompareTradeWindow(t *testing.T) {
	series := events(t)
	series.Window.Times.End = series.Window.Times.Start.Add(time.Minute)
	grain := stock.TradeGrain{Kind: stock.Grouped}
	q := stock.TradeRequest{EventWindow: series.Window, Grain: grain}
	a, b := syntheticTrade(t, 8), syntheticTrade(t, 11)
	a.Grain, b.Grain, a.Count, b.Count = grain, grain, 2, 5
	trades, err := queryTrades(t, series, q, b, a, a)
	if err != nil {
		t.Fatal(err)
	}
	records := 2
	summary := stock.TradeSummary{ID: q.ID, Day: q.Day, Times: q.Times, Grain: grain, Basis: stock.Unadjusted,
		Status: stock.Final, Reference: "independent-sum", Total: &records,
		Volume: num(800, model.UnitShare, ""), Amount: num(9999, model.UnitCurrency, model.CurrencyCNY)}
	got, err := stock.CompareTradeWindow(trades, summary)
	if err != nil || got.Records != records || got.Total == nil || *got.Total != records || got.Expected != nil ||
		got.Volume.Difference.Sign() != 0 || got.Amount == nil ||
		got.Amount.Difference.String() != "1" || got.Reference != summary.Reference {
		t.Fatal("同秒分笔或量额差异丢失", err)
	}
	for _, tc := range []struct {
		name   string
		change func(*stock.TradeSummary)
		want   error
	}{
		{"unknown count", func(s *stock.TradeSummary) { s.Total = nil }, model.ErrNotCovered},
		{"individual count", func(s *stock.TradeSummary) { n := 7; s.Total = &n }, model.ErrNotCovered},
		{"wrong venue", func(s *stock.TradeSummary) { s.ID.Venue = model.VenueBJSE }, model.ErrInvalidRequest},
		{"wrong day", func(s *stock.TradeSummary) { s.Day = "2000-02-05" }, model.ErrInvalidRequest},
		{"wrong interval", func(s *stock.TradeSummary) { s.Times.End = s.Times.End.Add(time.Second) }, model.ErrInvalidRequest},
		{"wrong grain", func(s *stock.TradeSummary) { s.Grain.Kind = stock.Tick }, model.ErrInvalidRequest},
		{"provisional", func(s *stock.TradeSummary) { s.Status = stock.Provisional }, model.ErrInvalidResult},
		{"amount unit", func(s *stock.TradeSummary) { s.Amount.Unit = model.UnitCent }, model.ErrInvalidResult},
		{"currency", func(s *stock.TradeSummary) { s.Amount.Currency = model.CurrencyUSD }, model.ErrInvalidResult},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := summary
			tc.change(&other)
			if _, err := stock.CompareTradeWindow(trades, other); !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
	noAmount := summary
	noAmount.Amount.Number = nil
	noAmount.Amount.Missing = model.MissingEmpty
	got, err = stock.CompareTradeWindow(trades, noAmount)
	if !errors.Is(err, stock.ErrMissingAmount) || !errors.Is(err, model.ErrPartial) || got.Amount != nil ||
		got.SummaryAmountMissing != model.MissingEmpty || got.MissingAmounts != 0 || got.Volume.Intraday.String() != "800" {
		t.Fatal("汇总未报额与明细未报额应区分", err)
	}
	b.Amount = nil
	trades, err = queryTrades(t, series, q, a, b)
	if err != nil {
		t.Fatal(err)
	}
	got, err = stock.CompareTradeWindow(trades, summary)
	if !errors.Is(err, stock.ErrMissingAmount) || !errors.Is(err, model.ErrPartial) || got.MissingAmounts != 1 ||
		got.Amount != nil || got.Volume.Intraday.String() != "800" {
		t.Fatal("缺额时只保留股数对账", err)
	}
	q.Expected = &stock.SequenceRange{First: 8, Last: 11}
	trades, err = queryTrades(t, series, q, a, b)
	if !errors.Is(err, stock.ErrSequenceGap) {
		t.Fatal(err)
	}
	if _, err := stock.CompareTradeWindow(trades, summary); !errors.Is(err, stock.ErrSequenceGap) {
		t.Fatal("已知缺口不能因条数相同而跳过", err)
	}
	q.Expected.Last = 9
	b.Sequence = 9
	summary.Total = nil
	trades, err = queryTrades(t, series, q, a, b)
	if err != nil {
		t.Fatal(err)
	}
	got, err = stock.CompareTradeWindow(trades, summary)
	if !errors.Is(err, stock.ErrMissingAmount) || got.Expected == nil || *got.Expected != *q.Expected ||
		got.Records != 2 || got.Total != nil || got.Volume.Difference.Sign() != 0 {
		t.Fatal("连续来源序列可独立核条数，缺额仍不能核金额", err)
	}
}
