package sh2_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh2"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

var selected = guanchao.Selection{Source: sh2.Source, Method: model.MethodFile, Use: admission.PersonalResearch}

const combined = `600000,2024070409250000,A,1,0,10,1,0,B,1,1,20240704092500
600000,2024070409250000,S,0,0,0,0,0,OCALL,2,1,20240704092500
600000,2024070409250000,D,1,0,0,1,0,B,3,1,20240704092500
600000,2024070409300010,T,4,3,10,3,30.00,B,5,1,20240704093000
600000,2024070409300010,T,4,8,10,2,20.00001,S,8,1,20240704093000
600000,2024070409300010,T,9,1,10,1,10,N,5,2,20240704093000
510050,2024070409300010,T,9,1,10,1,10,N,6,2,20240704093000`

func load(t *testing.T, day model.Date, layout sh2.Layout, text string) *sh2.File {
	t.Helper()
	f, err := sh2.Read(t.Context(), admission.PersonalResearch, sh2.Input{Format: table.CSV, Reader: strings.NewReader(text), Day: day, Layout: layout})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func period(day model.Date, start, end string) model.TimeRange {
	tm := func(raw string) time.Time {
		v, e := time.Parse(time.RFC3339, string(day)+"T"+raw+"+08:00")
		if e != nil {
			panic(e)
		}
		return v
	}
	return model.TimeRange{Start: tm(start), End: tm(end)}
}

func TestCombinedReportedAndStrict(t *testing.T) {
	f := load(t, "2024-07-04", sh2.StockTick, combined)
	if f.Counts() != (sh2.Counts{Rows: 7, Trades: 3, Other: 3, Excluded: 1}) || len(f.Streams()) != 2 {
		t.Fatal(f.Counts())
	}
	cfg := sh2.Config{Stream: f.Streams()[0], Times: period("2024-07-04", "09:30:00", "09:31:00"), Reference: "test", PageSize: 1}
	c, w, err := f.Client(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r, err := stock.QueryTradeDetails(t.Context(), c, selected, w)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnitMismatch) || !errors.Is(err, sh2.ErrUnconfirmed) || len(r.Result.Records) != 2 || r.CoverageVerified || r.SummaryChecked || r.Total != nil {
		t.Fatalf("原报 %v %+v", err, r)
	}
	a, b := r.Result.Records[0].Value, r.Result.Records[1].Value
	if *a.Sequence != 5 || *b.Sequence != 8 || a.At != b.At || a.Direction != stock.BuyerInitiated || b.Direction != stock.SellerInitiated || a.Fields["Qty"] != "3" || a.Volume != nil || a.Count != nil || b.Amount.Number.String() != "20.00001" {
		t.Fatal("通道、同秒或单位错误")
	}
	tick := stock.TradeGrain{Kind: stock.Tick}
	if _, err := stock.QueryTrades(t.Context(), c, selected, stock.TradeRequest{EventWindow: w, Grain: tick}); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("单位未证 %v", err)
	}
	cfg.VolumeUnit, cfg.ConfirmedCoverage = model.UnitShare, true
	c, w, err = f.Client(cfg)
	if err != nil {
		t.Fatal(err)
	}
	strict, err := stock.QueryTrades(t.Context(), c, selected, stock.TradeRequest{EventWindow: w, Grain: tick})
	if err != nil || len(strict.Result.Records) != 2 || strict.Expected != nil || strict.Result.Meta.Method != model.MethodFile {
		t.Fatalf("严格 %v %+v", err, strict)
	}
	n := 2
	amount, _ := model.ParseDecimal("50")
	qty := model.DecimalFromInt(5)
	sum := stock.TradeSummary{ID: w.ID, Day: w.Day, Times: w.Times, Grain: tick, Reference: "independent", Total: &n, Status: stock.Final, Basis: stock.Unadjusted,
		Volume: model.Value{Unit: model.UnitShare, Number: &qty}, Amount: model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Number: &amount}}
	cmp, err := stock.CompareTradeWindow(strict, sum)
	if err != nil || cmp.Volume.Difference.Sign() != 0 || cmp.Amount.Difference.String() != "0.00001" {
		t.Fatalf("同窗 %v %+v", err, cmp)
	}
	sum.Times.End = sum.Times.End.Add(time.Minute)
	if _, err := stock.CompareTradeWindow(strict, sum); err == nil {
		t.Fatal("跨交易阶段")
	}
	cfg.Stream = f.Streams()[1]
	other, w2, err := f.Client(cfg)
	if err != nil || w.Version == w2.Version {
		t.Fatal("通道版本相同")
	}
	detail, err := stock.QueryTradeDetails(t.Context(), other, selected, w2)
	if err != nil || len(detail.Result.Records) != 1 || *detail.Result.Records[0].Value.Sequence != 5 {
		t.Fatalf("跨通道 %v", err)
	}
}

func TestPostCloseAndMissingAmount(t *testing.T) {
	const rows = "688001,2023060115300000,11,5,,1,2,N,26,103"
	f := load(t, "2023-06-01", sh2.FpTradeTick, rows)
	cfg := sh2.Config{Stream: f.Streams()[0], Times: period("2023-06-01", "09:30:00", "15:30:00.000000001"), PageSize: 1, Reference: "scope", VolumeUnit: model.UnitShare, ConfirmedCoverage: true}
	if _, _, err := f.Client(cfg); !errors.Is(err, stock.ErrTradeDayTerms) {
		t.Fatal(err)
	}
	cfg.Times.Start = cfg.Times.End.Add(-25*time.Minute - time.Nanosecond)
	c, w, err := f.Client(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r, e := stock.QueryTradeDetails(t.Context(), c, selected, w)
	if e != nil || r.Missing.Amount != 1 || r.Result.Records[0].Value.Amount.Missing != model.MissingEmpty {
		t.Fatalf("缺额 %v", e)
	}
	w.Times.End = w.Times.End.Add(-time.Nanosecond)
	empty, e := stock.QueryTradeDetails(t.Context(), c, selected, w)
	if e != nil || !empty.Result.Empty() {
		t.Fatalf("截止边界 %v", e)
	}
}

func TestLegacyPartialAndRange(t *testing.T) {
	const row = "600000,2.02212060930001E+16,10,3,30,1,2,19,1,Y,1000,20221206093000"
	const bad = "600000,20221206093100100,10,3,private-value,1,2,24,1,B,1030,20221206093100"
	in := sh2.Input{Reader: strings.NewReader(row + "\n" + bad), Day: "2022-12-06", Layout: sh2.Tick, Format: table.CSV}
	f, err := sh2.Read(t.Context(), admission.PersonalResearch, in)
	var issue sh2.Issue
	if !errors.Is(err, model.ErrPartial) || !errors.As(err, &issue) || issue.Row != 2 || strings.Contains(fmt.Sprint(err, issue), "private-value") {
		t.Fatalf("行错误 %v", err)
	}
	cfg := sh2.Config{Stream: f.Streams()[0], Times: period(in.Day, "09:30:00", "09:32:00"), PageSize: 1, Reference: "scope", ConfirmedCoverage: true, VolumeUnit: model.UnitLot, SharesPerLot: 100}
	c, w, err := f.Client(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r, e := stock.QueryTradeDetails(t.Context(), c, selected, w)
	if !errors.Is(e, model.ErrData) || len(r.Result.Records) != 1 || r.Result.Failures[0].Coverage.Times.Start.Minute() != 31 {
		t.Fatalf("标注失败时间 %v %+v", e, r)
	}
	a := r.Result.Records[0].Value
	if a.At.Time().Nanosecond() != 100000000 || a.Direction != stock.DirectionUnknown || a.RawDirection != "Y" || a.Fields["BizIndex"] != "1000" {
		t.Fatal("时刻或原始方向")
	}
	w.Times.End = w.Times.End.Add(-time.Minute)
	strict, e := stock.QueryTrades(t.Context(), c, selected, stock.TradeRequest{EventWindow: w, Grain: stock.TradeGrain{Kind: stock.Tick}})
	if e != nil || len(strict.Result.Records) != 1 || strict.Result.Records[0].Value.Volume.Normalized.Number.String() != "300" {
		t.Fatalf("坏行影响其他范围 %v", e)
	}
}

func TestLicenseAndLayout(t *testing.T) {
	in := sh2.Input{Reader: strings.NewReader(combined), Day: "2024-07-04", Layout: sh2.StockTick, Format: table.CSV}
	if _, err := sh2.Read(t.Context(), "", in); !errors.Is(err, admission.ErrConditions) {
		t.Fatal(err)
	}
	in.Day = "2021-01-01"
	if _, err := sh2.Read(t.Context(), admission.PersonalResearch, in); !errors.Is(err, sh2.ErrLayout) {
		t.Fatal(err)
	}
	in.Day = "2024-07-04"
	f, e := sh2.Read(t.Context(), admission.PersonalResearch, in)
	if e != nil {
		t.Fatal(e)
	}
	cfg := sh2.Config{Stream: f.Streams()[0], PageSize: 1, Reference: "local", Times: period(in.Day, "09:30:00", "09:31:00")}
	c, w, e := f.Client(cfg, guanchao.WithEnvironment(guanchao.Server))
	if e != nil {
		t.Fatal(e)
	}
	if r, e := stock.QueryTradeDetails(t.Context(), c, selected, w); e == nil || len(r.Result.Records) != 0 {
		t.Fatal("服务器入口不应启用")
	}
}

func TestAuctionCannotProvePostClose(t *testing.T) {
	f := load(t, "2024-07-04", sh2.StockTick, combined)
	cfg := sh2.Config{Stream: f.Streams()[0], Times: period("2024-07-04", "15:05:00", "15:30:00.000000001"), PageSize: 2, Reference: "independent", ConfirmedCoverage: true, VolumeUnit: model.UnitShare}
	c, w, e := f.Client(cfg)
	if !errors.Is(e, stock.ErrTradeDayTerms) {
		if e != nil {
			t.Fatal(e)
		}
		result, err := stock.QueryTradeDetails(t.Context(), c, selected, w)
		t.Fatalf("竞价不能证明盘后空集，empty=%t，err=%v", result.Result.Empty(), err)
	}
	misplaced := strings.ReplaceAll(combined, "2024070409300010", "2024070415050010")
	in := sh2.Input{Reader: strings.NewReader(misplaced), Day: "2024-07-04", Layout: sh2.StockTick, Format: table.CSV}
	if _, err := sh2.Read(t.Context(), admission.PersonalResearch, in); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatalf("竞价混入盘后 %v", err)
	}
}
