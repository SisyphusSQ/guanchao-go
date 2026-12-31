package moneytree_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestHistoricalCNY(t *testing.T) {
	b := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "832000"}
	changed := b
	changed.Code = "920000"
	original := b
	original.Code = "920002"
	day := func(d model.Date) model.DateRange { return model.DateRange{Start: d, End: d} }
	input := []moneytree.HistoricalCNY{
		{ID: b, Dates: day("2025-09-30"), Reference: "mapping"},
		{ID: changed, Dates: day("2025-10-09"), Reference: "mapping"},
		{ID: original, Dates: day("2024-05-30"), Reference: "issue", Original920: true},
	}
	r := providertest.NewRecorder(time.Time{},
		issue("/daily_kline/origin/832000.BJ.csv"), providertest.Reply{Status: 404},
		issue("/daily_kline/origin/920000.BJ.csv"), csv("920000.BJ,20250930,1,1,1,1,,,,2,3\n920000.BJ,20251009,2,2,2,2,,,,3,4\n"),
		issue("/daily_kline/origin/920002.BJ.csv"), csv("920002.BJ,20240530,3,3,3,3,,,,4,5\n"),
	)
	cfg := moneytree.Config{Transport: r}
	for _, bad := range []moneytree.HistoricalCNY{
		{ID: original, Dates: day("2024-05-30"), Reference: "not-initial"},
		{ID: original, Dates: day("2024-05-29"), Reference: "too-early", Original920: true},
		{ID: b, Dates: day("2025-10-09"), Reference: "after"},
		{ID: b, Dates: day("2021-11-12"), Reference: "before"},
		{ID: changed, Dates: day("2025-10-09")},
	} {
		if _, err := moneytree.NewHistoricalClient(cfg, []moneytree.HistoricalCNY{bad}); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal("接受未确认历史区间", bad)
		}
	}
	c, err := moneytree.NewHistoricalClient(cfg, input, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	input[1].Dates.Start = "2025-09-30"
	if _, err := stock.QueryDaily(t.Context(), c, selection, stock.DailyRequest{ID: changed, Dates: input[1].Dates}); !errors.Is(err, model.ErrNotCovered) || len(r.Calls()) != 0 {
		t.Fatal("错误借用回填新码", err)
	}
	queries := []stock.DailyRequest{{ID: b, Dates: day("2025-09-30")}, {ID: changed, Dates: day("2025-10-09")}, {ID: original, Dates: day("2024-05-30")}}
	got, err := stock.QueryDailyBatch(t.Context(), c, selection, queries)
	if !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrPartial) || len(r.Calls()) != 6 || !errors.Is(got[0].Err, model.ErrNotCovered) || len(got[0].Daily.Result.Records) != 0 {
		t.Fatal("旧码缺文件时不换码", got, err, len(r.Calls()))
	}
	for _, item := range got[1:] {
		rows := item.Daily.Result.Records
		if item.Err != nil || len(rows) != 1 || rows[0].Value.Date != item.Request.Dates.Start || rows[0].Value.ID != item.Request.ID {
			t.Fatal(item)
		}
	}
}

func TestHistoricalSnapshotKeepsOriginalSymbol(t *testing.T) {
	b := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "832000"}
	dates := model.DateRange{Start: "2025-09-30", End: "2025-09-30"}
	r := providertest.NewRecorder(time.Time{}, issue("/daily_kline/date/20250930.csv"), csv("920000.BJ,20250930,10,11,9,10,,,,1,1\n"))
	c, err := moneytree.NewHistoricalClient(moneytree.Config{Transport: r, ByDate: true}, []moneytree.HistoricalCNY{{ID: b, Dates: dates, Reference: "old"}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := stock.QueryDaily(t.Context(), c, selection, stock.DailyRequest{ID: b, Dates: dates, Expected: []model.Date{dates.Start}})
	if !errors.Is(err, stock.ErrMissingDay) || len(out.Result.Records) != 0 || len(r.Calls()) != 2 {
		t.Fatal("截面只有新码时不能借用", err)
	}
}
