package minutecsv_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/minutecsv"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func options() minutecsv.Options {
	return minutecsv.Options{
		Layout: minutecsv.Chinese,
		ID:     model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"},
		Dates:  model.DateRange{Start: "2000-02-01", End: "2000-02-02"},
		Period: stock.Minute1, Label: stock.EndLabel, Basis: stock.Unadjusted,
		Status: stock.Provisional, Currency: model.CurrencyCNY, VolumeUnit: model.UnitShare,
		AmountUnit: model.UnitCurrency, Version: "demo-v1",
	}
}

const header = "时间,开盘,收盘,最高,最低,成交量,成交额,均价\n"
const first = "2000-02-01 11:30:00,12,12.10,12.20,11.98,123,1480.25,12.0346\n"

func TestFields(t *testing.T) {
	for _, tc := range []struct {
		layout minutecsv.Layout
		data   string
	}{
		{minutecsv.Chinese, "\ufeff" + header + first},
		{minutecsv.English, "day,open,high,low,close,volume,amount\n2000-02-01 11:30,12,12.20,11.98,12.10,123,1480.25"},
		{minutecsv.Split, "2000-02-01,11:30,12,12.20,11.98,12.10,123,1480.25"},
	} {
		t.Run(string(tc.layout), func(t *testing.T) {
			o := options()
			o.Layout = tc.layout
			r, err := minutecsv.Read(strings.NewReader(tc.data), o)
			if err != nil || len(r.Series.Rows) != 1 || len(r.Table.Rows) != 1 {
				t.Fatalf("rows %d: %v", len(r.Series.Rows), err)
			}
			b := r.Series.Rows[0]
			if b.At.String() != "2000-02-01T11:30:00+08:00" || b.ID != o.ID || b.Date != o.Dates.Start ||
				b.Period != o.Period || b.Label != o.Label || b.Status != o.Status || b.Version != o.Version ||
				b.Open.Number.String() != "12" || b.High.Number.String() != "12.20" || b.Low.Number.String() != "11.98" ||
				b.Close.Number.String() != "12.10" || b.Volume.Number.String() != "123" || b.Amount.Number.String() != "1480.25" {
				t.Fatal("时间、口径或量价字段不符")
			}
			if o.Layout == minutecsv.Chinese && r.Table.Rows[0].Cells[7].Raw != "12.0346" {
				t.Fatal("附加字段丢失")
			}
		})
	}
}

func TestLongerPeriodAndUnits(t *testing.T) {
	o := options()
	o.Period, o.Label = stock.Minute15, stock.StartLabel
	o.VolumeUnit, o.SharesPerLot, o.AmountUnit = model.UnitLot, 100, model.UnitThousand
	r, err := minutecsv.Read(strings.NewReader("时间,开盘,收盘,最高,最低,涨跌幅,涨跌额,成交量,成交额,振幅,换手率\n"+
		"2000-02-01 13:00,12,12.10,12.20,11.98,0,0,1.25,1.501,0,0.01"), o)
	if err != nil {
		t.Fatal(err)
	}
	v := r.Series.Rows[0]
	got, err := stock.NormalizeDaily(v.DailyInput)
	if err != nil || v.Label != stock.StartLabel || v.Period != stock.Minute15 ||
		got.Volume.Source.Unit != model.UnitLot || got.Volume.Normalized.Number.String() != "125" ||
		got.Amount.Normalized.Number.String() != "1501" || r.Table.Rows[0].Cells[10].Raw != "0.01" {
		t.Fatalf("股手换算、列序或原单位不符: %v", err)
	}
}

func TestRejectInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*minutecsv.Options)
		want   error
	}{
		{"unknown basis", func(o *minutecsv.Options) { o.Basis = "" }, stock.ErrPriceBasis},
		{"adjusted", func(o *minutecsv.Options) { o.Basis = stock.Adjusted }, stock.ErrPriceBasis},
		{"unknown label", func(o *minutecsv.Options) { o.Label = "" }, model.ErrInvalidRequest},
		{"lot without multiplier", func(o *minutecsv.Options) { o.VolumeUnit = model.UnitLot }, model.ErrMissingMultiplier},
		{"unknown amount unit", func(o *minutecsv.Options) { o.AmountUnit = "" }, model.ErrInvalidUnit},
		{"week", func(o *minutecsv.Options) { o.Period = stock.Week }, model.ErrUnsupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := options()
			tc.change(&o)
			_, err := minutecsv.Read(strings.NewReader(header+first), o)
			if !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}

func TestNoSilentLoss(t *testing.T) {
	r, err := minutecsv.Read(strings.NewReader(header+first+"2000-02-01 13:01,12"), options())
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, table.ErrWidth) || len(r.Table.Rows) != 1 || len(r.Series.Rows) != 0 {
		t.Fatalf("截断文件应保留表格诊断，禁止查询: %v", err)
	}
	for _, tc := range []struct {
		name string
		body string
		want error
	}{
		{"empty", header, stock.ErrBarGap},
		{"mixed table", "代码," + header + "000008," + first, table.ErrHeader},
		{"absent amount", strings.Replace(header, "成交额", "金额", 1) + first, table.ErrHeader},
		{"non-minute", header + strings.Replace(first, ":00,", ":01,", 1), model.ErrInvalidTime},
		{"outside", header + strings.Replace(first, "02-01", "02-04", 1), stock.ErrBarAlignment},
		{"sensitive", header + first + strings.Replace(first, "123", "privateValue", 1), model.ErrParse},
		{"zero open", header + first + strings.Replace(first, ",12,", ",0,", 1), model.ErrInvalidValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := minutecsv.Read(strings.NewReader(tc.body), options())
			if !errors.Is(err, tc.want) || len(r.Series.Rows) != 0 || strings.Contains(err.Error(), "privateValue") {
				t.Fatalf("rows %d: %v", len(r.Series.Rows), err)
			}
			if tc.name == "zero open" {
				var field *stock.FieldError
				if !errors.As(err, &field) || field.Field != "open" || !strings.Contains(err.Error(), "row 3") {
					t.Fatalf("未定位原行及缺失的开盘价: %v", err)
				}
			}
		})
	}
	o := options()
	o.Layout = minutecsv.Split
	if _, err := minutecsv.Read(strings.NewReader("2000-02-01,13:00,12,12,12,12,123"), o); !errors.Is(err, table.ErrWidth) {
		t.Fatalf("无表头缺列: %v", err)
	}
}
