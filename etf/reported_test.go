package etf_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestReportedListing(t *testing.T) {
	id := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "etf", Code: "510300"}
	received := at("2025-06-10T00:10:00+08:00")
	v := etf.ReportedQuote{ReportedQuote: stock.ReportedQuote{ID: id, Date: day, Received: *received}}
	if v.FreshnessAt(received.Time().Add(-time.Second), time.Minute) != stock.FreshnessUnknown || v.FreshnessAt(received.Time(), time.Minute) != stock.Stale {
		t.Fatal("次日收到的日期级报价应在取得后才可判旧")
	}
	q := etf.Listing{Instrument: id, Key: fund.ShareKey{Market: "CN", Product: "on-exchange", Share: "listed"}}
	d := directory(t, q)
	if _, err := v.ResolveListing(t.Context(), d, received.Time().Add(-time.Second)); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	if l, err := v.ResolveListing(t.Context(), d, received.Time()); err != nil || l != q {
		t.Fatal(l, err)
	}
	for _, tc := range []struct {
		currency model.Currency
		want     error
	}{{"", model.ErrNotCovered}, {"USD", model.ErrInvalidCurrency}, {"CNY", nil}} {
		dayRange := model.DateRange{Start: day, End: day}
		d, err := fund.NewDirectory("fixture", []fund.Snapshot{{Market: "CN", Dates: dayRange, Complete: true, Published: publi("2025-06-08T12:00:00Z"), Entries: []fund.Entry{
			{Product: fund.Product{ID: q.Key.Product, Name: "同名", Categories: []fund.Category{fund.ETF}}, Shares: []fund.Share{{ID: q.Key.Share, Class: fund.SingleClass, Currency: tc.currency, Routes: []fund.Route{{Channel: fund.Exchange, Venue: id.Venue, Code: id.Code}}}}},
			{Product: fund.Product{ID: "off-exchange", Name: "同名", Categories: []fund.Category{fund.Feeder}}, Shares: []fund.Share{{ID: "other", Class: "A", Currency: "CNY", Routes: []fund.Route{{Channel: fund.OffExchange, Code: id.Code}}}}},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		l, err := v.ResolveListing(t.Context(), d, received.Time())
		if !errors.Is(err, tc.want) || tc.want == nil && l != q {
			t.Fatal(l, err)
		}
	}
}
