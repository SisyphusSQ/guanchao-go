package indicator_test

import (
	"context"
	"errors"
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/equity"
	"github.com/SisyphusSQ/guanchao-go/indicator"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/stock/adjust"
)

type cyqQuote struct {
	low, high, close, volume int64
}

var cyqParams = indicator.CYQParams{Class: equity.AShare, Scope: equity.Unrestricted, Scale: 0, Decay: model.DecimalFromInt(1), MinTradingDays: 1}

func cyqDay(i int) model.Date { return must(model.Date("2000-01-01").AddDays(i)) }

func notice(name string) equity.Disclosure {
	return equity.Disclosure{ID: id, PlanID: name, Version: "v1", Reference: name + "-notice", Published: model.Publication{Day: "1999-12-31", Zone: "Asia/Shanghai"}}
}

func balance(i int, n int64) equity.CapitalChange {
	v := shares(n).Normalized
	return equity.CapitalChange{Disclosure: notice("capital-" + string(cyqDay(i))), Effective: cyqDay(i), Mode: equity.Snapshot, Class: equity.AShare, Scope: equity.Unrestricted, Reason: "合成余额",
		ShareCounts: equity.ShareCounts{Total: v, ClassTotal: v, Circulating: v, Restricted: shares(0).Normalized}}
}

func cyqDaily(t *testing.T, quotes []cyqQuote, expected []model.Date) (stock.DailyResult, error) {
	t.Helper()
	var rows []stock.DailyInput
	for i, x := range quotes {
		day := cyqDay(i)
		rows = append(rows, stock.DailyInput{ID: id, Date: day, Basis: stock.Unadjusted, Status: stock.Final, Version: "day-v1",
			Open: amount(x.close).Normalized, Low: amount(x.low).Normalized, High: amount(x.high).Normalized, Close: amount(x.close).Normalized,
			Volume: shares(x.volume).Normalized, Amount: amount(x.close * x.volume).Normalized})
	}
	dates := model.DateRange{Start: expected[0], End: expected[len(expected)-1]}
	source := must(stock.NewDailySource("cyq-daily", stock.DailySeries{ID: id, Dates: dates, Rows: rows}))
	client := guanchao.NewClient()
	if err := source.Register(client); err != nil {
		t.Fatal(err)
	}
	return stock.QueryDaily(context.Background(), client, guanchao.Selection{Source: "cyq-daily", Method: model.MethodCustom},
		stock.DailyRequest{ID: id, Dates: dates, Expected: expected, Order: stock.Descending})
}

func cyqInput(t *testing.T, quotes []cyqQuote, capital ...equity.CapitalChange) indicator.CYQInput {
	t.Helper()
	var expected []model.Date
	for i := range quotes {
		expected = append(expected, cyqDay(i))
	}
	daily := must(cyqDaily(t, quotes, expected))
	return indicator.CYQInput{Daily: daily, Capital: must(equity.NewCapitalBook("cyq-shares", capital, nil)),
		Adjustment: adjust.Input{ExDates: []adjust.ExDate{}}, AsOf: time.Date(2001, 1, 1, 8, 0, 0, 0, time.UTC)}
}

func fraction(t *testing.T, name string, v *big.Rat, want string) {
	t.Helper()
	r, ok := new(big.Rat).SetString(want)
	if !ok || v == nil || v.Cmp(r) != 0 {
		t.Fatalf("%s 预期 %s，实际 %v", name, want, v)
	}
}

func costRange(t *testing.T, got indicator.CostInterval, low, high, concentration string) {
	t.Helper()
	if got.Low.String() != low || got.High.String() != high {
		t.Fatalf("成本区间预期 [%s,%s]，实际 %+v", low, high, got)
	}
	fraction(t, "集中度", got.Concentration, concentration)
}

func totalWeight(t *testing.T, e *indicator.CYQEstimate) {
	t.Helper()
	if e == nil || !e.Estimated {
		t.Fatal("缺少估算标记")
	}
	sum := new(big.Rat)
	for _, b := range e.Distribution {
		if b.Weight.Sign() <= 0 || b.PerTick.Sign() <= 0 {
			t.Fatalf("非正权重 %+v", b)
		}
		sum.Add(sum, b.Weight)
	}
	fraction(t, "权重和", sum, "1")
}

func TestCYQManualReplay(t *testing.T) {
	ctx := context.Background()
	quotes := []cyqQuote{{10, 10, 10, 30}, {10, 10, 10, 0}, {11, 13, 12, 60}, {20, 39, 30, 100}}
	var prior []indicator.CYQDay
	for i := range quotes {
		in := cyqInput(t, quotes[:i+1], balance(0, 100))
		before := cyqInput(t, quotes[:i+1], balance(0, 100))
		r := must(indicator.CYQ(ctx, in, cyqParams))
		if !reflect.DeepEqual(before.Daily, in.Daily) || !reflect.DeepEqual(r, must(indicator.CYQ(ctx, in, cyqParams))) {
			t.Fatal("重复计算或原始日线变化")
		}
		if i > 0 && !reflect.DeepEqual(prior, r.Days[:i]) {
			t.Fatal("追加日线改变了既有每日依据")
		}
		prior = r.Days
		e := r.Estimate
		totalWeight(t, e)
		if e.Date != cyqDay(i) || r.Prices.Anchor != cyqDay(0) || r.Dates.End != cyqDay(i) || r.Params != cyqParams || r.Method == "" {
			t.Fatal("结果未保留参数或范围")
		}
		fraction(t, "替换", r.Days[i].Replacement, []string{"1", "0", "3/5", "1"}[i])
		switch i {
		case 0, 1:
			fraction(t, "均价", e.AverageCost, "10")
			fraction(t, "同价不计获利", e.ProfitRatio, "0")
			costRange(t, e.Cost70, "10", "10", "0")
			costRange(t, e.Cost90, "10", "10", "0")
		case 2:
			// 10 元占 2/5，11、12、13 元各占 1/5。峰按单档权重判断。
			if len(e.Distribution) != 2 || len(e.Peaks) != 1 || e.Peaks[0].Low.String() != "10" {
				t.Fatal(e.Distribution, e.Peaks)
			}
			fraction(t, "首档权重", e.Distribution[0].Weight, "2/5")
			fraction(t, "其余每档", e.Distribution[1].PerTick, "1/5")
			fraction(t, "均价", e.AverageCost, "56/5")
			fraction(t, "获利", e.ProfitRatio, "3/5")
			costRange(t, e.Cost70, "10", "13", "3/23")
			costRange(t, e.Cost90, "10", "13", "3/23")
			p := cyqParams
			p.Decay = must(model.ParseDecimal("0.5"))
			slow := must(indicator.CYQ(ctx, in, p)).Estimate
			totalWeight(t, slow)
			fraction(t, "减慢衰减后均价", slow.AverageCost, "53/5")
			fraction(t, "减慢衰减后获利", slow.ProfitRatio, "4/5")
			costRange(t, slow.Cost70, "10", "12", "1/11")
			costRange(t, slow.Cost90, "10", "13", "3/23")
		case 3:
			// 完全替换后每档恰好 5%，分位等于累计边界时不向右跨一档。
			if len(e.Distribution) != 1 || len(e.Peaks) != 1 {
				t.Fatal("连续等权档应合并")
			}
			fraction(t, "每档", e.Distribution[0].PerTick, "1/20")
			fraction(t, "均价", e.AverageCost, "59/2")
			fraction(t, "获利", e.ProfitRatio, "1/2")
			costRange(t, e.Cost70, "22", "36", "7/29")
			costRange(t, e.Cost90, "20", "38", "9/29")
		}
	}
}

func TestCYQShareChangeAndAdjustment(t *testing.T) {
	// 每十股转增十股，第二天流通量翻倍。第二天原价 12 元折回首日为 24 元。
	in := cyqInput(t, []cyqQuote{{20, 20, 20, 30}, {12, 12, 12, 100}}, balance(0, 100), balance(1, 200))
	ten := model.DecimalFromInt(10)
	in.Adjustment = adjust.Input{Actions: must(equity.NewBook("cyq-actions", []equity.Plan{{
		Disclosure: notice("bonus"), Stage: equity.Implemented, Actions: []equity.Action{{Kind: equity.Capitalization,
			Base: &ten, Amount: shares(10).Normalized, Dates: equity.Dates{Ex: cyqDay(1)}}},
	}})), ExDates: []adjust.ExDate{{Date: cyqDay(1), Previous: cyqDay(0), Expected: []equity.Kind{equity.Capitalization}}}}
	r := must(indicator.CYQ(context.Background(), in, cyqParams))
	totalWeight(t, r.Estimate)
	fraction(t, "首日股本", r.Days[0].Turnover, "3/10")
	fraction(t, "次日股本", r.Days[1].Turnover, "1/2")
	fraction(t, "归一倍率", r.Prices.Result.Records[1].Value.Ratio, "2")
	fraction(t, "均价", r.Estimate.AverageCost, "22")
	fraction(t, "获利", r.Estimate.ProfitRatio, "1/2")
	if len(r.Estimate.Peaks) != 2 || r.Days[1].Close.String() != "24" || r.Days[1].Shares.Effective != cyqDay(1) ||
		r.Days[0].Shares.Evidence[0].Version != "v1" || r.Prices.Steps[0].Events[0].Version != "v1" ||
		r.Prices.Result.Records[0].Value.Raw.Version != "day-v1" {
		t.Fatal("并列峰或复权股本依据丢失")
	}
}

func TestCYQMissingQuote(t *testing.T) {
	quotes := []cyqQuote{{10, 10, 10, 10}}
	in := cyqInput(t, quotes, balance(0, 100))
	partial, err := cyqDaily(t, quotes, []model.Date{cyqDay(0), cyqDay(1)})
	if !errors.Is(err, stock.ErrMissingDay) {
		t.Fatal("日线应返回应报缺口", err)
	}
	in.Daily = partial
	r, err := indicator.CYQ(context.Background(), in, cyqParams)
	if !errors.Is(err, indicator.ErrCYQHistory) || !errors.Is(err, stock.ErrMissingDay) || r.Estimate != nil {
		t.Fatalf("应保留日线缺口且不输出估算，实际 %+v, %v", r.Estimate, err)
	}
}

func TestCYQLimits(t *testing.T) {
	quotes := []cyqQuote{{10, 10, 10, 10}, {11, 11, 11, 30}}
	cases := []struct {
		name   string
		change func(*indicator.CYQInput, *indicator.CYQParams)
		want   error
	}{
		{"无股本", func(in *indicator.CYQInput, p *indicator.CYQParams) { in.Capital = nil }, indicator.ErrCYQFloat},
		{"仅有期末股本", func(in *indicator.CYQInput, p *indicator.CYQParams) {
			in.Capital = must(equity.NewCapitalBook("end", []equity.CapitalChange{balance(1, 100)}, nil))
		}, model.ErrNotCovered},
		{"尚未披露股本", func(in *indicator.CYQInput, p *indicator.CYQParams) {
			s := balance(0, 100)
			s.Published.Day = "2001-01-02"
			in.Capital = must(equity.NewCapitalBook("future", []equity.CapitalChange{s}, nil))
		}, indicator.ErrCYQFloat},
		{"股本断档", func(in *indicator.CYQInput, p *indicator.CYQParams) {
			s := balance(0, 100)
			s.Through = cyqDay(0)
			in.Capital = must(equity.NewCapitalBook("gap", []equity.CapitalChange{s}, nil))
		}, indicator.ErrCYQFloat},
		{"零股本", func(in *indicator.CYQInput, p *indicator.CYQParams) {
			s := balance(0, 100)
			s.Restricted, s.Circulating = s.Circulating, shares(0).Normalized
			in.Capital = must(equity.NewCapitalBook("zero", []equity.CapitalChange{s}, nil))
		}, indicator.ErrCYQFloat},
		{"换手超过一", func(in *indicator.CYQInput, p *indicator.CYQParams) {
			in.Capital = must(equity.NewCapitalBook("tiny", []equity.CapitalChange{balance(0, 20)}, nil))
		}, indicator.ErrCYQTurnover},
		{"无除权依据", func(in *indicator.CYQInput, p *indicator.CYQParams) { in.Adjustment = adjust.Input{} }, adjust.ErrMissingFactor},
		{"复权口径混用", func(in *indicator.CYQInput, p *indicator.CYQParams) {
			var rows []adjust.Factor
			for i, base := range []string{"first", "other"} {
				rows = append(rows, adjust.Factor{ID: id, Date: cyqDay(i), Convention: adjust.Multiply, Definition: "累计乘数", Basis: base, Version: "v1", Reference: "factor", Published: notice("factor").Published,
					Value: must(model.ParseValue("1", model.UnitRatio, ""))})
			}
			in.Adjustment = adjust.Input{Factors: must(adjust.NewFactorBook("factors", rows))}
		}, adjust.ErrFactorBasis},
		{"未核交易日", func(in *indicator.CYQInput, p *indicator.CYQParams) { in.Daily.ExpectedChecked = false }, indicator.ErrCYQHistory},
		{"历史不足", func(in *indicator.CYQInput, p *indicator.CYQParams) { p.MinTradingDays = 3 }, indicator.ErrCYQHistory},
		{"全无成交", func(in *indicator.CYQInput, p *indicator.CYQParams) {
			*in = cyqInput(t, []cyqQuote{{10, 10, 10, 0}}, balance(0, 100))
		}, indicator.ErrCYQHistory},
		{"非法衰减", func(in *indicator.CYQInput, p *indicator.CYQParams) { p.Decay = model.DecimalFromInt(2) }, model.ErrInvalidRequest},
		{"非法精度", func(in *indicator.CYQInput, p *indicator.CYQParams) { p.Scale = 19 }, model.ErrInvalidRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cyqInput(t, quotes, balance(0, 100)), cyqParams
			tc.change(&in, &p)
			r, err := indicator.CYQ(context.Background(), in, p)
			if !errors.Is(err, tc.want) || r.Estimate != nil {
				t.Fatalf("结果 %+v, 错误 %v", r.Estimate, err)
			}
		})
	}
}
