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

func TestDailyReference(t *testing.T) {
	const day model.Date = "2025-10-09"
	const beijing = "920001.BJ,20251009,10,11,9,10.120,10.1000,,,1.42,1.420\n"
	const lines = "000008.SZ,20251009,10,10,10,10,,,,1,\n" +
		"600003.SH,20251009,20,20,20,20,0,,,0.00,0\n"
	bj := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920001"}
	r := providertest.NewRecorder(time.Time{}, issue("/daily_kline/date/20251009.csv"), csv(lines+beijing+beijing))
	cfg := moneytree.Config{Transport: r, ByDate: true, ConfirmedCNY: []model.InstrumentID{bj, sh, sz, bj}}
	c, err := moneytree.NewClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	out, err := guanchao.Query(t.Context(), c, moneytree.DailyReferenceEndpoint(), selection, day)
	if err != nil || len(out.Records) != 3 || out.Meta.Collected == nil {
		t.Fatal("名单去重、空金额及日期截面", err)
	}
	a, b, d := out.Records[0].Value, out.Records[1].Value, out.Records[2].Value
	if a.ID != bj || a.Date != day || a.Close.Number.String() != "10.120" || a.PreClose.Number.String() != "10.1000" ||
		a.PreClose.Currency != model.CurrencyCNY || a.Volume.Unit != model.UnitLot || a.Volume.Number.String() != "1.42" ||
		b.ID != sh || b.Volume.Number.String() != "0.00" || b.PreClose.Number.Sign() != 0 ||
		d.ID != sz || d.PreClose.Number != nil || d.PreClose.Missing != model.MissingEmpty {
		t.Fatal("身份、精度、零量或空基准错误")
	}
	daily, err := stock.QueryDaily(t.Context(), c, selection, stock.DailyRequest{ID: bj, Dates: model.DateRange{Start: day, End: day}})
	if err != nil || len(r.Calls()) != 2 || daily.Result.Meta.Collected.String() != out.Meta.Collected.String() {
		t.Fatal("日线未复用同一份文件", err)
	}
}

func TestDailyReferenceGaps(t *testing.T) {
	bj := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920001"}
	missing := sh
	missing.Code = "600004"
	const conflict = "000008.SZ,20000131,13.100,14,12,13.0200,13,,,2.19,3.01940\n"
	r := providertest.NewRecorder(time.Time{}, issue(first), csv(row+conflict+other))
	cfg := moneytree.Config{Transport: r, ByDate: true, ConfirmedCNY: []model.InstrumentID{bj, sh, missing, sz}}
	c, err := moneytree.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ep := moneytree.DailyReferenceEndpoint()
	out, err := guanchao.Query(t.Context(), c, ep, selection, request.Dates.Start)
	if !errors.Is(err, model.ErrPartial) || len(out.Records) != 1 || out.Records[0].Value.ID != sh || len(out.Failures) != 3 ||
		!errors.Is(out.Failures[0].Err, model.ErrNotCovered) || errors.Is(out.Failures[0].Err, stock.ErrMissingDay) ||
		!errors.Is(out.Failures[1].Err, stock.ErrMissingDay) || !errors.Is(out.Failures[2].Err, stock.ErrConflict) {
		t.Fatal("缺行、换码前未覆盖和参考价冲突未分开", err)
	}
	cfg.ConfirmedCNY = []model.InstrumentID{bj}
	c, err = moneytree.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(t.Context(), c, ep, selection, model.Date("2025-09-30")); !errors.Is(err, model.ErrNotCovered) || len(r.Calls()) != 2 {
		t.Fatal("换码前无适用证券不得发起请求", err)
	}
}
