package indicator_test

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/indicator"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var id = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}
var annual = indicator.Annualization{Period: stock.Day, PeriodsPerYear: 252}

func amount(x int64) model.Conversion {
	n := model.DecimalFromInt(x)
	return model.Conversion{Normalized: model.Value{Number: &n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}}
}

func shares(x int64) model.Conversion {
	n := model.DecimalFromInt(x)
	return model.Conversion{Normalized: model.Value{Number: &n, Unit: model.UnitShare}}
}

func daily(t *testing.T, closes ...int64) []stock.Bar {
	t.Helper()
	out := make([]stock.Bar, len(closes))
	for i, c := range closes {
		d, err := model.Date("2000-01-01").AddDays(i)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = stock.Bar{Period: stock.Day, DailyBar: stock.DailyBar{
			ID: id, Date: d, Status: stock.Final, Basis: stock.Unadjusted, Close: amount(c), High: amount(c + 1), Low: amount(c - 1)}}
	}
	return out
}

func must[T any](x T, err error) T {
	if err != nil {
		panic(err)
	}
	return x
}

// 预期数值使用绝对或相对 1e-11，缺失原因须完全一致。
func check(t *testing.T, name string, i int, got indicator.Value, want any) {
	t.Helper()
	switch x := want.(type) {
	case indicator.Missing:
		if got.Number != nil || got.Missing != x {
			t.Fatalf("%s[%d] 应缺失 %s，得到 %+v", name, i, x, got)
		}
	case float64:
		if got.Number == nil || got.Missing != "" {
			t.Fatalf("%s[%d] 应为 %g，得到 %+v", name, i, x, got)
		}
		if !(math.Abs(*got.Number-x) <= 1e-11*max(1, math.Abs(x))) {
			t.Fatalf("%s[%d] 应为 %.16g，得到 %.16g", name, i, x, *got.Number)
		}
	default:
		t.Fatalf("未知期望类型 %T", want)
	}
}

func expect(t *testing.T, name string, line indicator.Line, want ...any) {
	t.Helper()
	if len(line.Values) != len(want) {
		t.Fatalf("%s 输出长度 %d，应为 %d", name, len(line.Values), len(want))
	}
	for i, x := range want {
		check(t, name, i, line.Values[i], x)
	}
}

func TestHandCalculated(t *testing.T) {
	b := daily(t, 10, 12, 11, 15, 14)
	w := indicator.Warmup
	expect(t, "MA", must(indicator.MA(b, 2)), w, 11., 11.5, 13., 14.5)
	expect(t, "EMA", must(indicator.EMA(b, 2)), w, 11., 11., 41./3, 125./9)
	m := must(indicator.MACD(b, 2, 3, 2))
	expect(t, "DIF", m.DIF, w, w, 0., 2./3, 7./18)
	expect(t, "DEA", m.DEA, w, w, w, 1./3, 10./27)
	expect(t, "柱", m.Histogram, w, w, w, 1./3, 1./54)
	expect(t, "RSI", must(indicator.RSI(b, 2)), w, w, 200./3, 1000./11, 200./3)
	k := must(indicator.KDJ(b, 2, 2, 2))
	expect(t, "K", k.K, w, 62.5, 575./12, 525./8, 2375./48)
	expect(t, "D", k.D, w, 56.25, 625./12, 2825./48, 325./6)
	expect(t, "J", k.J, w, 75., 475./12, 475./6, 1925./48)
	bands := must(indicator.BOLL(b, 2, 2))
	expect(t, "上轨", bands.Upper, w, 13., 12.5, 17., 15.5)
	expect(t, "中轨", bands.Middle, w, 11., 11.5, 13., 14.5)
	expect(t, "下轨", bands.Lower, w, 9., 10.5, 9., 13.5)
	expect(t, "ATR", must(indicator.ATR(b, 2)), w, 2.5, 2.25, 3.625, 2.8125)
	// 两笔对数收益的样本标准差等于两者之差的绝对值除以根号二。
	scale := math.Sqrt(126)
	hv := must(indicator.HistoricalVolatility(b, 2, annual))
	expect(t, "HV", hv, w, w, scale*math.Log(144./110), scale*math.Log(180./121), scale*math.Log(225./154))
	if hv.Unit != model.UnitRatio || k.K.Unit != model.UnitPercent || m.DIF.Currency != model.CurrencyCNY {
		t.Fatal("单位或币种不符")
	}
}

func TestFlatAndGaps(t *testing.T) {
	b := daily(t, 10, 10, 10, 10)
	for i := range b {
		b[i].High, b[i].Low = b[i].Close, b[i].Close
	}
	w, g, z := indicator.Warmup, indicator.Gap, indicator.ZeroDenominator
	expect(t, "平盘 RSI", must(indicator.RSI(b, 2)), w, w, z, z)
	expect(t, "平盘 K", must(indicator.KDJ(b, 2, 3, 3)).K, w, z, z, z)
	expect(t, "平盘 ATR", must(indicator.ATR(b, 2)), w, 0., 0., 0.)
	expect(t, "平盘 HV", must(indicator.HistoricalVolatility(b, 2, annual)), w, w, 0., 0.)
	expect(t, "平盘下轨", must(indicator.BOLL(b, 2, 2)).Lower, w, 10., 10., 10.)
	expect(t, "单向 RSI", must(indicator.RSI(daily(t, 10, 11, 12, 11, 10), 1)), w, 100., 100., 0., 0.)
	b = daily(t, 10, 12, 11, 13, 14, 15, 16)
	b[2].Volume = shares(0)
	b[5].Incomplete = true
	b[6].Status = stock.Provisional
	expect(t, "无成交 EMA", must(indicator.EMA(b, 2)), w, 11., g, w, 13.5, g, g)
	expect(t, "无成交 MA", must(indicator.MA(b, 2)), w, 11., g, w, 13.5, g, g)
	b = daily(t, 10, 12, 11)
	b[1].High = model.Conversion{}
	expect(t, "缺最高价", must(indicator.ATR(b, 1)), 2., g, 2.)
	expect(t, "仅收盘", must(indicator.MA(b, 1)), 10., 12., 11.)
	b[1].Close = model.Conversion{}
	expect(t, "缺收盘", must(indicator.MA(b, 1)), 10., g, 11.)
	expect(t, "超长窗口", must(indicator.MA(daily(t, 10, 11), math.MaxInt)), w, w)
	wire := must(json.Marshal(must(indicator.ATR(daily(t, 10, 10), 2))))
	var line indicator.Line
	if err := json.Unmarshal(wire, &line); err != nil {
		t.Fatal(err)
	}
	expect(t, "序列化预热", line, w, 2.)
}

func TestInputErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		change func([]stock.Bar)
		want   error
	}{
		"重复": {func(b []stock.Bar) { b[1].Date = b[0].Date }, stock.ErrBarAlignment},
		"倒序": {func(b []stock.Bar) { b[0], b[1] = b[1], b[0] }, stock.ErrBarAlignment},
		"周期": {func(b []stock.Bar) { b[1].Period = stock.Minute5 }, stock.ErrBarAlignment},
		"证券": {func(b []stock.Bar) { b[1].ID.Code = "000009" }, stock.ErrBarTerms},
		"复权": {func(b []stock.Bar) { b[1].Basis = stock.Adjusted }, stock.ErrBarTerms},
		"基准": {func(b []stock.Bar) {
			b[0].Basis, b[1].Basis = stock.Adjusted, stock.Adjusted
			b[0].Version, b[1].Version = "base1", "base2"
		}, stock.ErrBarTerms},
		"币种": {func(b []stock.Bar) { b[1].Close.Normalized.Currency = model.CurrencyUSD }, stock.ErrBarTerms},
		"负价": {func(b []stock.Bar) { b[1].Close = amount(-1) }, model.ErrInvalidValue},
		"高低": {func(b []stock.Bar) { b[1].Low = amount(14) }, model.ErrInvalidValue},
	} {
		t.Run(name, func(t *testing.T) {
			b := daily(t, 10, 11)
			tc.change(b)
			if _, err := indicator.ATR(b, 1); !errors.Is(err, tc.want) || !errors.Is(err, model.ErrData) {
				t.Fatalf("错误 %v", err)
			}
		})
	}
	b := daily(t, 10, 20)
	for _, v := range []float64{0, -1, math.NaN(), math.Inf(1), math.MaxFloat64} {
		if _, err := indicator.BOLL(b, 2, v); !errors.Is(err, model.ErrInvalidRequest) {
			t.Errorf("倍数 %g: %v", v, err)
		}
	}
	_, e1 := indicator.HistoricalVolatility(b, 2, indicator.Annualization{Period: stock.Week, PeriodsPerYear: 52})
	_, e2 := indicator.HistoricalVolatility(b, 1, annual)
	_, e3 := indicator.MACD(b, 3, 2, 2)
	_, e4 := indicator.KDJ(b, 2, 0, 1)
	_, e5 := indicator.MA(b, 0)
	_, e6 := indicator.RSI(b, -1)
	_, e7 := indicator.HistoricalVolatility(b, 2, indicator.Annualization{Period: stock.Day})
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7} {
		if !errors.Is(err, model.ErrInvalidRequest) {
			t.Errorf("参数组 %d 未拒绝: %v", i, err)
		}
	}
}

func priceLines(b []stock.Bar) map[string]indicator.Line {
	m := must(indicator.MACD(b, 12, 26, 9))
	k := must(indicator.KDJ(b, 9, 3, 3))
	bb := must(indicator.BOLL(b, 20, 2))
	return map[string]indicator.Line{
		"MA": must(indicator.MA(b, 20)), "EMA": must(indicator.EMA(b, 20)),
		"DIF": m.DIF, "DEA": m.DEA, "柱": m.Histogram, "RSI": must(indicator.RSI(b, 14)),
		"K": k.K, "D": k.D, "J": k.J, "上轨": bb.Upper, "中轨": bb.Middle, "下轨": bb.Lower,
		"ATR": must(indicator.ATR(b, 14)), "HV": must(indicator.HistoricalVolatility(b, 20, annual)),
	}
}

func TestNoMutationOrLookahead(t *testing.T) {
	var closes []int64
	for i := 0; i < 161; i++ {
		closes = append(closes, int64(i*i%37+10))
	}
	b := daily(t, closes...)
	b[61].Close = model.Conversion{}
	before := daily(t, closes...)
	before[61].Close = model.Conversion{}
	prefix, all := priceLines(b[:109]), priceLines(b)
	if !reflect.DeepEqual(all, priceLines(b)) {
		t.Fatal("重复计算发生变化")
	}
	if !reflect.DeepEqual(before, b) {
		t.Fatal("写入输入")
	}
	for name, s := range priceLines(b[62:]) {
		line := all[name].Values
		if !reflect.DeepEqual(prefix[name].Values, line[:109]) {
			t.Fatalf("%s 追加后前缀变化", name)
		}
		check(t, name, 61, line[61], indicator.Gap)
		for i, v := range s.Values {
			if v.Number == nil {
				check(t, name, i+62, line[i+62], v.Missing)
			} else {
				check(t, name, i+62, line[i+62], *v.Number)
			}
		}
	}
}

func TestSmallDecimalChanges(t *testing.T) {
	b := daily(t, 10, 10, 10, 10)
	for i, x := range []string{"1", "1.000000000000000001", "1.000000000000000002", "1"} {
		v := must(model.ParseValue(x, model.UnitCurrency, model.CurrencyCNY))
		b[i].Close = model.Conversion{Normalized: v}
		b[i].High, b[i].Low = b[i].Close, b[i].Close
	}
	w := indicator.Warmup
	expect(t, "微小涨幅 RSI", must(indicator.RSI(b, 2)), w, w, 100., 100./3)
	expect(t, "微小涨幅 K", must(indicator.KDJ(b, 2, 1, 1)).K, w, 100., 100., 0.)
	for name, v := range map[string]indicator.Value{
		"ATR": must(indicator.ATR(b, 2)).Values[2],
		"DIF": must(indicator.MACD(b, 1, 2, 2)).DIF.Values[2],
		"HV":  must(indicator.HistoricalVolatility(b, 2, annual)).Values[3],
	} {
		if v.Number == nil || !(*v.Number > 0) {
			t.Fatalf("%s 的变动被当作零", name)
		}
	}
}

func TestPeriodAndAdjustedInputs(t *testing.T) {
	for _, tc := range []struct {
		period stock.Period
		ranges []model.DateRange
	}{
		{stock.Week, []model.DateRange{{Start: "2000-01-03", End: "2000-01-09"}, {Start: "2000-01-10", End: "2000-01-16"}}},
		{stock.Month, []model.DateRange{{Start: "2000-01-01", End: "2000-01-31"}, {Start: "2000-02-01", End: "2000-02-29"}}},
	} {
		b := daily(t, 10, 12)
		for i := range b {
			b[i].Period, b[i].Window.Dates, b[i].Date = tc.period, tc.ranges[i], tc.ranges[i].Start
			b[i].Basis, b[i].Version = stock.Adjusted, "forward-20000103-v1"
		}
		line := must(indicator.MA(b, 2))
		expect(t, string(tc.period), line, indicator.Warmup, 11.)
		if line.Period != tc.period {
			t.Fatalf("输出周期 %s", line.Period)
		}
	}
}
