package tradecsv_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/tradecsv"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const header = "交易所,证券代码,源序号,时间,成交价,成交量,成交额,方向,合并笔数,区间结束\n"
const first = "XSHE,000008,31,2000-02-02T10:00:00.000+08:00,11.05,4,4.413,,3,\n"
const second = "XSHE,000008,32,2000-02-02T10:00:00.000+08:00,11.08,2,2.210,up,2,\n"

func options() tradecsv.Options {
	start := time.Date(2000, 2, 2, 2, 0, 0, 0, time.UTC)
	return tradecsv.Options{
		Source: "synthetic",
		Series: stock.EventSeries{
			Window: stock.EventWindow{
				ID:  model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"},
				Day: "2000-02-02", Version: "sample", Times: model.TimeRange{Start: start, End: start.Add(time.Minute)},
			},
			Precision: model.PrecisionMillisecond, PageSize: 1,
		},
		Grain: stock.TradeGrain{Kind: stock.Grouped}, Basis: stock.Unadjusted,
		Currency: model.CurrencyCNY, VolumeUnit: model.UnitLot, SharesPerLot: 100, AmountUnit: model.UnitThousand,
	}
}

func query(t *testing.T, o tradecsv.Options, csv string) (stock.TradeResult, error) {
	t.Helper()
	src, err := tradecsv.Read(strings.NewReader(csv), o)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err := src.Register(c); err != nil {
		t.Fatal(err)
	}
	return stock.QueryTrades(context.Background(), c, guanchao.Selection{Source: o.Source, Method: model.MethodCustom},
		stock.TradeRequest{EventWindow: o.Series.Window, Grain: o.Grain})
}

func TestGrouped(t *testing.T) {
	out, err := query(t, options(), "\ufeff"+header+second+first+second)
	if err != nil || len(out.Result.Records) != 2 || !out.OutOfOrder || len(out.Duplicates) != 1 {
		t.Fatal("重放和同秒多笔", err)
	}
	a, b := out.Result.Records[0].Value, out.Result.Records[1].Value
	if a.Sequence != 31 || b.Sequence != 32 || a.Count != 3 || a.At.FractionDigits() != 3 ||
		a.Direction != stock.DirectionUnknown || b.Direction != stock.Uptick || a.Volume.Source.Unit != model.UnitLot ||
		a.Volume.Normalized.Number.String() != "400" || a.Amount.Normalized.Number.String() != "4413" {
		t.Fatal("原始身份、成交额、方向或股手换算不符")
	}
}

func TestSlices(t *testing.T) {
	o := options()
	o.Grain = stock.TradeGrain{Kind: stock.TimeSlice, Interval: 3 * time.Second}
	const row = "证券代码,交易所,时间,源序号,区间结束,成交量,成交价\n000008,XSHE,2000-02-02T10:00:00+08:00,12,2000-02-02T10:00:03+08:00,3,11.07"
	out, err := query(t, o, row)
	if err != nil || len(out.Result.Records) != 1 {
		t.Fatal(err)
	}
	a := out.Result.Records[0].Value
	if a.Grain != o.Grain || a.Count != 0 || a.Amount != nil || a.Direction != stock.DirectionUnknown {
		t.Fatal("时间片不能补造笔数、金额、方向")
	}
	if _, err := tradecsv.Read(strings.NewReader(strings.Replace(row, ":03+", ":04+", 1)), o); !errors.Is(err, stock.ErrSliceBoundary) {
		t.Fatal("来源区间不符", err)
	}
	if _, err := tradecsv.Read(strings.NewReader(header+strings.Replace(first, ",3,", ",0,", 1)), o); !errors.Is(err, stock.ErrTradeGrain) {
		t.Fatal("实报零笔不能当作未提供笔数", err)
	}
}

func TestMissingValues(t *testing.T) {
	data := strings.Replace(first, "4.413", "", 1)
	out, err := query(t, options(), header+data)
	if err != nil || len(out.Result.Records) != 1 {
		t.Fatal(err)
	}
	amount := out.Result.Records[0].Value.Amount
	if amount == nil || amount.Normalized.Number != nil || amount.Source.Missing != model.MissingEmpty {
		t.Fatal("成交额空格不能归零或自动回填")
	}
}

func TestIncompleteOrAmbiguous(t *testing.T) {
	for _, tc := range []struct {
		name, csv string
		want      error
	}{
		{"truncated", header + first + "XSHE,000008", table.ErrWidth},
		{"empty", header, stock.ErrEventGap},
		{"missing id", strings.Replace(header+first, "源序号", "行号", 1), table.ErrHeader},
		{"mixed code", header + strings.Replace(first, "000008", "000009", 1), model.ErrInvalidInstrumentID},
		{"invalid seq", header + strings.Replace(first, ",31,", ",privateValue,", 1), model.ErrInvalidValue},
		{"unknown count", header + strings.Replace(first, ",3,", ",,", 1), stock.ErrTradeGrain},
		{"unknown time", header + strings.Replace(first, "+08:00", "", 1), model.ErrInvalidTime},
		{"invalid amount", header + strings.Replace(first, "4.413", "privateValue", 1), model.ErrInvalidDecimal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, err := tradecsv.Read(strings.NewReader(tc.csv), options())
			if src != nil || !errors.Is(err, tc.want) || strings.Contains(err.Error(), "privateValue") {
				t.Fatal("未隔离错误输入", err)
			}
		})
	}
	o := options()
	o.Grain = stock.TradeGrain{Kind: stock.Tick}
	if _, err := tradecsv.Read(strings.NewReader(header+first), o); !errors.Is(err, stock.ErrTradeGrain) {
		t.Fatal("不能读取为逐笔", err)
	}
}
