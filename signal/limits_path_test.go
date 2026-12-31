package signal_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/signal"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func limitShares(n int64) model.Value {
	x := model.DecimalFromInt(n)
	return model.Value{Unit: model.UnitShare, Number: &x}
}

type limitFixture struct {
	prices []int
	ohlc   [4]int
	amount int
}

// 实际笔数、各笔价格与另一份独立编写的日线对账。合成市场只有一分钟，
// 首批三笔发生在同一秒，故必须按序号判断开板。按两条一页读取。
func limitTape(t *testing.T, f limitFixture, option string) signal.LimitQuery {
	t.Helper()
	ctx := context.Background()
	id := limitID(model.VenueXSHE, "AAA")
	q := limitQuery(id, "2026-07-06", calendar.Open)
	day := q.Dates.Start
	row := limitRow(id, day, "10", "10")
	money := func(n int) model.Value { return *limitValue(fmt.Sprint(n), model.CurrencyCNY) }
	bar := stock.DailyInput{ID: id, Date: day, Basis: stock.Unadjusted, Status: stock.Final, Version: "daily-v1",
		Open: money(f.ohlc[0]), High: money(f.ohlc[1]), Low: money(f.ohlc[2]), Close: money(f.ohlc[3]),
		Volume: limitShares(int64(100 * len(f.prices))), Amount: money(f.amount)}
	c := guanchao.NewClient()
	source := limitMust(stock.NewDailySource("local-price", stock.DailySeries{ID: id, Dates: q.Dates, Rows: []stock.DailyInput{bar}}))
	if err := source.Register(c); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "local-price", Method: model.MethodCustom}
	daily := limitMust(stock.QueryDaily(ctx, c, sel, stock.DailyRequest{ID: id, Dates: q.Dates}))
	row.Daily, row.FinalClose = &daily, nil
	start := limitMust(model.ParseInstant("2026-07-06T10:00:00+08:00")).Time()
	w := stock.EventWindow{ID: id, Day: day, Version: "ticks-v1", Times: model.TimeRange{Start: start, End: start.Add(time.Minute)}}
	series := stock.EventSeries{Window: w, Precision: model.PrecisionSecond, PageSize: 2}
	if option == "断层" {
		series.Gaps = []model.TimeRange{{Start: start.Add(20 * time.Second), End: start.Add(22 * time.Second)}}
	}
	grain := stock.TradeGrain{Kind: stock.Tick}
	count := uint64(1)
	if option == "分笔" {
		grain.Kind = stock.Grouped
		count = 2
	}
	if option == "精度未知" {
		series.Precision = model.PrecisionUnknown
	}
	var rows []stock.TradeInput
	for i, x := range f.prices {
		if i == 1 && option == "缺号" {
			continue
		}
		at := limitMust(model.ParseInstant(fmt.Sprintf("2026-07-06T10:00:%02d+08:00", 1+i/3)))
		e := stock.Event{ID: id, Day: day, Basis: stock.Unadjusted, Version: w.Version, At: at, Sequence: uint64(71 + i)}
		amount := money(x * 100)
		tr := stock.TradeInput{Event: e, Count: count, Grain: grain, Price: money(x), Volume: limitShares(100), Amount: &amount}
		if option == "缺成交额" && i == 0 {
			tr.Amount = nil
		}
		rows = append(rows, tr)
	}
	ts := limitMust(stock.NewTradeSource(sel.Source, series, grain, rows))
	if err := ts.Register(c); err != nil {
		t.Fatal(err)
	}
	expected := &stock.SequenceRange{First: 71, Last: uint64(70 + len(f.prices))}
	trades, err := stock.QueryTrades(ctx, c, sel, stock.TradeRequest{EventWindow: w, Grain: grain, Expected: expected})
	if err != nil && option != "缺号" && option != "断层" {
		t.Fatal(err)
	}
	row.Trades = &trades
	row.Terms = &stock.TradeDayTerms{FullDay: w.Times, Reference: "test-session"}
	switch option {
	case "无全天口径":
		row.Terms = nil
	case "未核笔数":
		row.Trades.Expected = nil
	case "日线":
		row.Trades, row.Terms = nil, nil
	}
	q.Inputs = []signal.LimitInput{row}
	return q
}

func TestLimitPaths(t *testing.T) {
	for _, tc := range []struct {
		name               string
		f                  limitFixture
		down, flat, failed bool
		opened, resealed   int
		first, last        uint64
	}{
		{"一字板", limitFixture{[]int{11, 11}, [4]int{11, 11, 11, 11}, 2200}, false, true, false, 0, 0, 71, 71},
		{"触板即开", limitFixture{[]int{10, 11, 10}, [4]int{10, 11, 10, 10}, 3100}, false, false, true, 1, 0, 72, 72},
		{"两开两回封", limitFixture{[]int{11, 10, 11, 10, 10, 11, 11}, [4]int{11, 11, 10, 11}, 7400}, false, false, false, 2, 2, 71, 76},
		{"跌停回封", limitFixture{[]int{10, 9, 9, 10, 9}, [4]int{10, 10, 9, 9}, 4700}, true, false, false, 1, 1, 72, 75},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := limitTape(t, tc.f, "")
			got := limitMust(signal.AnalyzeLimits(context.Background(), q))
			if !reflect.DeepEqual(got, limitMust(signal.AnalyzeLimits(context.Background(), q))) {
				t.Fatal("同一输入重复计算不一致")
			}
			if _, err := json.Marshal(got); err != nil {
				t.Fatal(err)
			}
			d := got.Result.Records[0].Value
			s := d.Upper
			if tc.down {
				s = d.Lower
			}
			p := s.Path
			if !*s.Touched || *s.Flat != tc.flat || *s.Failed != tc.failed || *s.AtClose == tc.failed || p == nil ||
				p.Openings != tc.opened || p.Reseals != tc.resealed || p.First.Sequence != tc.first || p.Last.Sequence != tc.last ||
				p.First.At.String() != "2026-07-06T10:00:01+08:00" || len(p.Events) != 1+tc.opened+tc.resealed {
				t.Fatal(d, p)
			}
			if tc.name == "两开两回封" && (p.Events[1].Kind != signal.LimitOpened || p.Events[2].Kind != signal.LimitResealed ||
				p.Events[1].At.String() != p.Events[2].At.String() || p.Last.At.String() != "2026-07-06T10:00:02+08:00") {
				t.Fatal(p.Events)
			}
		})
	}
}

func TestLimitPathEvidence(t *testing.T) {
	for _, opt := range []string{"日线", "断层", "缺号", "缺成交额", "无全天口径", "未核笔数", "分笔", "金额不符", "开盘不符", "精度未知"} {
		t.Run(opt, func(t *testing.T) {
			f := limitFixture{[]int{10, 11, 10}, [4]int{10, 11, 10, 10}, 3100}
			if opt == "金额不符" {
				f.amount++
			}
			if opt == "开盘不符" {
				f.ohlc[0] = 11
			}
			q := limitTape(t, f, opt)
			out, err := signal.AnalyzeLimits(context.Background(), q)
			d := out.Result.Records[0].Value
			if d.Status != signal.LimitKnown || !*d.Upper.Failed || *d.Upper.AtClose || out.Stats[0].UpperFailed != 1 {
				t.Fatal(d)
			}
			if opt == "精度未知" {
				if err != nil || d.Upper.Path.First.At != nil || d.Upper.Path.Openings != 1 {
					t.Fatal(d, err)
				}
				return
			}
			if d.Upper.Path != nil || d.Lower.Path != nil {
				t.Fatal("缺少全天证据仍给出盘中路径")
			}
			if opt == "日线" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, signal.ErrLimitPath) || !errors.Is(err, model.ErrPartial) {
				t.Fatal(err)
			}
			if opt == "断层" && !errors.Is(err, stock.ErrEventGap) || opt == "缺号" && !errors.Is(err, stock.ErrSequenceGap) {
				t.Fatal(err)
			}
		})
	}
}
