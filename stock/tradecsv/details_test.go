package tradecsv_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/tradecsv"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func detailOptions(venue model.Venue) tradecsv.DetailOptions {
	return tradecsv.DetailOptions{
		ID:  model.InstrumentID{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Code: "000008"},
		Day: "2000-02-02", Version: "sample", Currency: model.CurrencyCNY,
	}
}

func TestDetailsKeepSourceOrderAndLots(t *testing.T) {
	const labels = "时间,成交价,手数,买卖盘性质"
	const repeated = "10:00:01.020,11.00,2,买盘\n"
	const csv = "\ufeff" + labels + "\n" + repeated + repeated + "10:00:01.020,11.01,0,卖盘\n10:00:00.010,11.02, ,"
	o := detailOptions(model.VenueXSHG)
	out, err := tradecsv.ReadDetails(strings.NewReader(csv), o)
	if err != nil || len(out.Rows) != 4 || !slices.Equal(out.Header, strings.Split(labels, ",")) {
		t.Fatal("源列及行数", err)
	}
	for _, v := range out.Rows {
		if v.ID != o.ID || v.Day != o.Day || v.Version != o.Version || v.Sequence != nil || v.Count != nil ||
			v.Grain != (stock.TradeGrain{}) || v.Amount != nil || v.Direction != stock.DirectionUnknown {
			t.Fatal("缺省字段、方向或来源身份不符")
		}
	}
	a, b, c, d := out.Rows[0], out.Rows[1], out.Rows[2], out.Rows[3]
	if a.At.String() != "2000-02-02T10:00:01.020+08:00" || b.RawDirection != "买盘" || a.Price.Number.String() != "11.00" ||
		b.Volume.Unit != model.UnitLot || b.Volume.Number.String() != "2" || c.Volume.Number.Sign() != 0 ||
		d.Volume.Missing != model.MissingEmpty || d.Fields["手数"] != " " || !d.At.Time().Before(a.At.Time()) {
		t.Fatal("同秒重复、原文、实报零、空白或乱序未保留")
	}
	o.VolumeUnit = model.UnitShare
	if _, err := tradecsv.ReadDetails(strings.NewReader(csv), o); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal("手数与股冲突", err)
	}
}

func TestDetailsReportedAmountAndUnmappedFields(t *testing.T) {
	const csv = "成交时间,成交价格,价格变动,成交量,成交金额,性质,备注\n" +
		"10:20:00,11.000,0.00,20,0,中性盘,\" 甲,乙 \"\n" +
		"10:20:01,,--,10,,买盘,"
	o := detailOptions(model.VenueBJSE)
	o.VolumeUnit, o.AmountUnit = model.UnitShare, model.UnitCurrency
	out, err := tradecsv.ReadDetails(strings.NewReader(csv), o)
	if err != nil || len(out.Rows) != 2 {
		t.Fatal(err)
	}
	a, b := out.Rows[0], out.Rows[1]
	if a.RawDirection != "中性盘" || a.Fields["备注"] != " 甲,乙 " || a.Volume.Unit != model.UnitShare ||
		a.Price.Number.String() != "11.000" || a.Amount.Number.Sign() != 0 || a.Amount.Currency != model.CurrencyCNY ||
		b.Price.Missing != model.MissingEmpty || b.Amount.Missing != model.MissingEmpty || b.Fields["价格变动"] != "--" {
		t.Fatal("原始文本、缺值和实报金额应独立保留")
	}
}

func TestDetailsVolumeOrAmountAlone(t *testing.T) {
	for _, field := range []string{"成交量", "成交额"} {
		o := detailOptions(model.VenueXSHE)
		if field == "成交量" {
			o.VolumeUnit, o.Currency = model.UnitShare, ""
		} else {
			o.AmountUnit = model.UnitCurrency
		}
		out, err := tradecsv.ReadDetails(strings.NewReader("时间,"+field+"\n10:00:00,0"), o)
		if err != nil || len(out.Rows) != 1 {
			t.Fatal(field, err)
		}
		v := out.Rows[0]
		present, absent := v.Volume, v.Amount
		if field == "成交额" {
			present, absent = v.Amount, v.Volume
		}
		if present == nil || present.Number == nil || present.Number.Sign() != 0 || absent != nil || v.Price != nil {
			t.Fatal("仅实报量或额时保留零，未给出的列不补值", field)
		}
	}
}

func TestDetailsRequireUnitsOnlyForMappedValues(t *testing.T) {
	for _, tc := range []struct {
		field    string
		currency model.Currency
		amount   model.Unit
	}{
		{"成交量", "", ""},
		{"成交价", "", ""},
		{"成交额", model.CurrencyCNY, ""},
		{"成交金额", "", model.UnitCurrency},
	} {
		o := detailOptions(model.VenueXSHE)
		o.Currency, o.AmountUnit = tc.currency, tc.amount
		csv := "时间," + tc.field + "\n09:30:00,1"
		if _, err := tradecsv.ReadDetails(strings.NewReader(csv), o); !errors.Is(err, model.ErrInvalidRequest) || errors.Is(err, model.ErrParse) {
			t.Errorf("%s 缺少单位或币种应归为调用参数错误，实际为 %v", tc.field, err)
		}
	}
}

func TestDetailsCheckSymbolWithoutInterpretingKind(t *testing.T) {
	const csv = "symbol,name,ticktime,price,volume,prev_price,kind\nsz000008,示例,09:25:00,9.98,50000,9.99,D"
	o := detailOptions(model.VenueXSHE)
	o.VolumeUnit = model.UnitShare
	out, err := tradecsv.ReadDetails(strings.NewReader(csv), o)
	if err != nil || len(out.Rows) != 1 {
		t.Fatal(err)
	}
	v := out.Rows[0]
	if v.Price.Number.String() != "9.98" || v.Volume.Unit != model.UnitShare || v.Volume.Number.String() != "50000" ||
		v.Fields["prev_price"] != "9.99" || v.Fields["name"] != "示例" || v.RawDirection != "D" || v.Direction != stock.DirectionUnknown {
		t.Fatal("英文表头的映射和附加字段")
	}
	o.ID.Venue = model.VenueXSHG
	if _, err := tradecsv.ReadDetails(strings.NewReader(csv), o); !errors.Is(err, model.ErrInvalidInstrumentID) {
		t.Fatal("不应接受同代码、不同市场", err)
	}
}

func TestDetailsMixedHeadersCheckSymbol(t *testing.T) {
	o := detailOptions(model.VenueXSHE)
	o.ID.Code = "000001"
	for _, symbol := range []string{"sh600000", "sz000002", "600000", "xx000001"} {
		csv := "symbol,时间,price\n" + symbol + ",09:30:00,12"
		if _, err := tradecsv.ReadDetails(strings.NewReader(csv), o); !errors.Is(err, model.ErrInvalidInstrumentID) {
			t.Errorf("混合表头未拒绝不符的 symbol %s", symbol)
		}
	}
	const csv = "symbol,时间,最新价,开盘,最高,最低,收盘,买一价\n000001,09:30:00,12,11,13,10,11,11.99"
	out, err := tradecsv.ReadDetails(strings.NewReader(csv), o)
	if err != nil || len(out.Rows) != 1 || out.Rows[0].Price.Number.String() != "12" || out.Rows[0].Fields["买一价"] != "11.99" {
		t.Fatal("仅有本地代码时核对元数据，保留原报最新价及附带报价", err)
	}
}

func TestDetailsGBKWithBook(t *testing.T) {
	// 按教学表的列结构自编，买卖五档仍为各自独立的源列。
	const labels = "市场代码,证券代码,时间,最新价,成交笔数,成交额,成交量,方向," +
		"买一价,买二价,买三价,买四价,买五价,卖一价,卖二价,卖三价,卖四价,卖五价," +
		"买一量,买二量,买三量,买四量,买五量,卖一量,卖二量,卖三量,卖四量,卖五量"
	const book = "10.00,9.99,9.98,9.97,9.96,10.01,10.02,10.03,10.04,10.05,2,3,4,5,6,7,8,9,10,11"
	const csv = labels + "\r\n" +
		"SZ,000008,2000-02-02 10:00:00,10.0000,0,0.0000,0,B," + book + "\r\n" +
		"SZ,000008,2000-02-02 10:00:00,10.0100,2,0.0000,0,S," + book
	data, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	o := detailOptions(model.VenueXSHE)
	o.Encoding, o.VolumeUnit, o.AmountUnit = table.GBK, model.UnitLot, model.UnitCurrency
	out, err := tradecsv.ReadDetails(bytes.NewReader(data), o)
	if err != nil || len(out.Rows) != 2 || len(out.Header) != 28 {
		t.Fatal("按 GBK 直接解码 28 列", err)
	}
	for i, v := range out.Rows {
		if v.Count == nil || *v.Count != uint64(i*2) || v.Grain.Kind != "" || v.Sequence != nil ||
			v.Direction != stock.DirectionUnknown || v.RawDirection != v.Fields["方向"] ||
			v.Price.Number.String() != v.Fields["最新价"] || v.Volume.Number.Sign() != 0 || v.Amount.Number.Sign() != 0 {
			t.Fatal("实报笔数和零量额不能推算身份、粒度或方向")
		}
		for j, want := range strings.Split(book, ",") {
			if v.Fields[out.Header[8+j]] != want {
				t.Fatal("附带的盘口列不符", 8+j)
			}
		}
	}
}

func TestDetailsOptionalSequenceAndCount(t *testing.T) {
	o := detailOptions(model.VenueXSHE)
	o.VolumeUnit, o.AmountUnit = model.UnitLot, model.UnitThousand
	csv := header + second + first + strings.Replace(first, ",31,", ",0,", 1) +
		strings.NewReplacer(",31,", ",,", ",3,", ",,").Replace(first)
	out, err := tradecsv.ReadDetails(strings.NewReader(csv), o)
	if err != nil || len(out.Rows) != 4 {
		t.Fatal(err)
	}
	a, b, c, d := out.Rows[0], out.Rows[1], out.Rows[2], out.Rows[3]
	if *a.Sequence != 32 || *b.Sequence != 31 || *c.Sequence != 0 || d.Sequence != nil || d.Count != nil ||
		a.Direction != stock.Uptick || *b.Count != 3 || b.Amount.Number.String() != "4.413" || b.Amount.Unit != model.UnitThousand {
		t.Fatal("原报表的序号、笔数、量额和方向未保留")
	}
	if raw, ok := d.Fields["源序号"]; !ok || raw != "" {
		t.Fatal("序号为空仍须保留原列")
	}
}

func TestDetailsRejectInvalidInputWithoutPrefix(t *testing.T) {
	o := detailOptions(model.VenueXSHE)
	o.VolumeUnit, o.AmountUnit = model.UnitLot, model.UnitCurrency
	for _, tc := range []struct {
		name, csv string
		want      error
	}{
		{"bar", "时间,开盘,最高,最低,收盘,成交量,成交额\n10:00:00,1,1,1,1,1,1", table.ErrHeader},
		{"bar with count", "时间,开盘价,最高价,最低价,收盘价,成交笔数\n10:00:00,1,1,1,1,2", table.ErrHeader},
		{"bar with sequence", "时间,open,high,low,close,源序号\n10:00:00,1,1,1,1,7", table.ErrHeader},
		{"ambiguous", "时间,成交价,成交价格\n10:00:00,1,2", table.ErrHeader},
		{"empty", header, stock.ErrEventGap},
		{"truncated", header + first + "XSHE,000008", table.ErrWidth},
		{"wrong market", header + first + strings.Replace(first, "XSHE", "XSHG", 1), model.ErrInvalidInstrumentID},
		{"wrong code", header + first + strings.Replace(first, "000008", "000009", 1), model.ErrInvalidInstrumentID},
		{"wrong date", header + first + strings.Replace(first, "2000-02-02", "2000-02-03", 1), model.ErrInvalidTime},
		{"precision", "时间,手数\n10:00:00.1234567890,2", model.ErrInvalidTime},
		{"count", header + first + strings.Replace(first, ",3,", ",privateValue,", 1), model.ErrInvalidValue},
		{"price", header + first + strings.Replace(first, "11.05", "privateValue", 1), model.ErrInvalidDecimal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := tradecsv.ReadDetails(strings.NewReader(tc.csv), o)
			if !errors.Is(err, tc.want) || len(out.Rows) != 0 || strings.Contains(err.Error(), "privateValue") {
				t.Fatal("无效记录不能被跳过或泄漏", err)
			}
		})
	}
}
