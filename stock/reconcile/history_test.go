package reconcile_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

var aligned = reconcile.Terms{Prices: reconcile.SameScope, Trading: reconcile.SameScope, Reference: "matching-auction-session"}

func TestDailyPairs(t *testing.T) {
	q, a, b := pair(t, calendar.Open, calendar.Closed, calendar.Open)
	stamp, _ := model.ParseInstant("2001-01-05T01:00:00Z")
	a.Result.Meta.Collected, b.Result.Meta.Collected = &stamp, &stamp
	row := &b.Result.Records[0].Value
	row.Volume, _ = value(t, "1120", model.UnitShare).Convert(model.UnitShare, nil)
	h, err := reconcile.DailyPairs(q, a, b, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.SameSource || h.Independent || h.Equal != 5 || h.Different != 1 || h.Skipped != 1 || len(h.Pairs) != 2 {
		t.Fatal(h, err)
	}
	if h.Pairs[0].Deltas[4].Value.Cmp(model.DecimalFromInt(1)) != 0 || !errors.Is(h.Pairs[1].Issue, model.ErrNotCovered) {
		t.Fatal(h)
	}
	terms := aligned
	terms.Trading = reconcile.UnknownScope
	h, err = reconcile.DailyPairs(q, a, b, terms)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Equal != 4 || h.Unconfirmed != 2 || h.Pairs[0].Deltas[4].Value.Sign() != 1 {
		t.Fatal(h, err)
	}
	terms.Trading = reconcile.DifferentScope
	h, err = reconcile.DailyPairs(q, a, b, terms)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Pairs[0].Deltas[4].Value != nil {
		t.Fatal(h, err)
	}
	data, e := json.Marshal(h)
	if e != nil || strings.Contains(string(data)+fmt.Sprintf("%#v", h), "10.291001") {
		t.Fatal("输出含有原始量额", e)
	}
	row.Basis = stock.Adjusted
	h, err = reconcile.DailyPairs(q, a, b, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || !errors.Is(h.Pairs[0].Issue, stock.ErrPriceBasis) || len(h.Pairs[0].Deltas) != 0 {
		t.Fatal(h, err)
	}
}

func minute(t *testing.T, shift int, label stock.Label) stock.BarResult {
	t.Helper()
	_, a, _ := pair(t, calendar.Open)
	v := a.Result.Records[0].Value
	meta := a.Result.Meta
	meta.Source = "local-minute"
	meta.Method = model.MethodCustom
	meta.Precision = model.PrecisionMinute
	stamp, _ := model.ParseInstant("2001-01-05T01:00:00Z")
	meta.Collected = &stamp
	start := time.Date(2001, 1, 2, 9, 30+shift, 0, 0, time.FixedZone("Asia/Shanghai", 28800))
	end := start.Add(time.Minute)
	tm := start
	if label == stock.EndLabel {
		tm = end.UTC()
	}
	at, _ := model.ParseInstant(tm.Format(time.RFC3339))
	raw := stock.BarInput{DailyInput: stock.DailyInput{ID: v.ID, Date: v.Date, Basis: v.Basis, Status: v.Status, Version: v.Version, Open: v.Open.Source, High: v.High.Source, Low: v.Low.Source, Close: v.Close.Source, Volume: v.Volume.Source, Amount: v.Amount.Source, Lot: v.Volume.Spec}, Period: stock.Minute1, Label: label, At: &at}
	row := stock.Bar{DailyBar: v, Window: stock.Window{Dates: *meta.Coverage.Dates, Times: &model.TimeRange{Start: start, End: end}}, At: &at, Period: stock.Minute1, Label: label, Count: 1, Inputs: []model.Record[stock.BarInput]{{Value: raw}}}
	return stock.BarResult{Input: meta, From: stock.Minute1, Result: model.Result[stock.Bar]{Meta: meta, Completeness: model.Complete, Records: []model.Record[stock.Bar]{{Value: row}}}}
}

func TestBarPairs(t *testing.T) {
	a, b := minute(t, 0, stock.StartLabel), minute(t, 0, stock.EndLabel)
	id := a.Result.Records[0].Value.ID
	h, err := reconcile.BarPairs(id, stock.Minute1, a, b, aligned)
	if err != nil || !h.SameSource || h.Independent || h.Equal != 6 {
		t.Fatal(h, err)
	}
	terms := aligned
	terms.IndependentReference = "unsupported"
	if _, e := reconcile.BarPairs(id, stock.Minute1, a, b, terms); !errors.Is(e, model.ErrInvalidRequest) {
		t.Fatal(e)
	}
	h, err = reconcile.BarPairs(id, stock.Minute1, a, minute(t, 1, stock.StartLabel), aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Skipped != 2 || h.Equal != 0 {
		t.Fatal("不同区间误并", h, err)
	}
	b.Result.Records[0].Value.InProgress = true
	h, err = reconcile.BarPairs(id, stock.Minute1, a, b, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Skipped != 1 || h.Equal != 0 {
		t.Fatal("未完窗口", h, err)
	}
	b.Result.Records[0].Value.InProgress = false
	b.Result.Records[0].Value.Volume.Normalized.Number = nil
	h, err = reconcile.BarPairs(id, stock.Minute1, a, b, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Equal != 0 {
		t.Fatal("归一列失真", h, err)
	}
}

func TestBarPairsEvidence(t *testing.T) {
	a, b := minute(t, 0, stock.StartLabel), minute(t, 0, stock.EndLabel)
	id := a.Result.Records[0].Value.ID
	win := a.Result.Records[0].Value.Window
	tooEarly, _ := model.ParseInstant(win.Times.Start.Format(time.RFC3339))
	b.Input.Collected = &tooEarly
	h, err := reconcile.BarPairs(id, stock.Minute1, a, b, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Skipped != 1 || !errors.Is(h.Pairs[0].Issue, model.ErrTimeUncertain) {
		t.Fatal("过早取得", h, err)
	}
	a.Result.Records, b.Result.Records = nil, nil
	a.Pending = []stock.Window{win}
	b.Gaps = []stock.BarGap{{Period: stock.Minute1, Window: win, Reason: stock.ErrBarGap}}
	h, err = reconcile.BarPairs(id, stock.Minute1, a, b, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || len(h.Pairs) != 0 || len(h.Left.Pending) != 1 || len(h.Right.Gaps) != 1 || !errors.Is(h.Right.Gaps[0].Reason, stock.ErrBarGap) {
		t.Fatal("两侧均缺时保留窗口", h, err)
	}
}

func TestNativeVersusComputed(t *testing.T) {
	// 春节前一周只有 2025-01-27 开市。原生周线与日线聚合取自同一个服务。
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600008"}
	cal, err := cn.Plan(id.Venue)
	if err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := stock.BarRequest{ID: id, Period: stock.Week, Dates: model.DateRange{Start: "2025-01-27", End: "2025-02-02"}, Calendar: cal, AsOf: time.Date(2025, 2, 3, 0, 0, 0, 0, time.UTC)}
	client := func() *guanchao.Client {
		r := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: `{"data":{"600008.SH":{"timestamp":[1737907200000],"open":[11],"high":[12],"low":[10],"close":[11.5],"volume":[9],"amount":[10200.00]}}}`})
		c, err := tickflow.NewClient(tickflow.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{id}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, err := stock.QueryBars(t.Context(), client(), sel, q)
	if err != nil {
		t.Fatal(err)
	}
	b, err := stock.Aggregate(t.Context(), client(), sel, q, stock.Day)
	if err != nil {
		t.Fatal(err)
	}
	h, err := reconcile.BarPairs(id, stock.Week, a, b, aligned)
	if err != nil || h.Equal != 6 || !h.SameSource || h.Independent || h.Right.From != stock.Day || h.Right.Output.Origin != model.OriginDerived || len(h.Pairs[0].Right.Inputs) != 1 || h.Pairs[0].Left.Status != stock.Provisional {
		t.Fatal(h, err)
	}

	// 聚合产物没有 Record.Meta，原始输入的单条出处仍可能覆盖批次。
	earlier := b.Input
	before, _ := model.ParseInstant("2025-01-26T15:59:59Z")
	earlier.Collected = &before
	b.Result.Records[0].Value.Inputs[0].Meta = &earlier
	h, err = reconcile.BarPairs(id, stock.Week, a, b, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Equal != 0 || h.Skipped != 1 || !errors.Is(h.Pairs[0].Issue, model.ErrTimeUncertain) {
		t.Fatal("日线采集早于交易日", h, err)
	}
}

func TestAggregatedMinuteCollection(t *testing.T) {
	left := minute(t, 0, stock.EndLabel)
	native := &left.Result.Records[0].Value
	id := native.ID
	end := native.Window.Times.Start.Add(5 * time.Minute)
	stamp, _ := model.ParseInstant(end.Format(time.RFC3339))
	native.Window.Times.End = end
	native.At = &stamp
	native.Period = stock.Minute5
	native.Inputs[0].Value.At = native.At
	native.Inputs[0].Value.Period = native.Period
	native.Volume, _ = value(t, "5605", model.UnitShare).Convert(model.UnitShare, nil)
	native.Amount = yuan(t, "51455.005")
	raw := &native.Inputs[0].Value
	raw.Volume, raw.Amount, raw.Lot = native.Volume.Source, native.Amount.Source, nil
	left.From = stock.Minute5

	right := left
	right.From = stock.Minute1
	right.Result.Meta.Source = "stock.aggregate"
	right.Result.Meta.Method = model.MethodCompute
	right.Result.Meta.Origin = model.OriginDerived
	right.Result.Meta.Collected = nil
	out := *native
	out.Inputs = nil
	for i := range 5 {
		one := minute(t, i, stock.StartLabel)
		out.Inputs = append(out.Inputs, one.Result.Records[0].Value.Inputs[0])
	}
	out.Count = len(out.Inputs)
	right.Result.Records = []model.Record[stock.Bar]{{Value: out}}
	meta := right.Input
	out.Inputs[1].Meta = &meta
	setTime := func(offset time.Duration) {
		at, _ := model.ParseInstant(out.Inputs[1].Value.At.Time().Add(offset).Format(time.RFC3339))
		meta.Collected = &at
	}
	setTime(59 * time.Second)
	h, err := reconcile.BarPairs(id, stock.Minute5, left, right, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Skipped != 1 || !errors.Is(h.Pairs[0].Issue, model.ErrTimeUncertain) {
		t.Fatal("合成分钟输入尚未结束", h, err)
	}
	setTime(time.Minute)
	h, err = reconcile.BarPairs(id, stock.Minute5, left, right, aligned)
	if err != nil || h.Equal != 6 {
		t.Fatal("已到输入结束，无须等整段结束", h, err)
	}
}

func TestDailyPairsCollectionBoundary(t *testing.T) {
	q, a, b := pair(t, calendar.Open)
	early, _ := model.ParseInstant("2001-01-02T13:19:59.999999999+08:00")
	end, _ := model.ParseInstant("2001-01-02T05:20:00Z")
	a.Result.Meta.Collected, b.Result.Meta.Collected = &early, &end
	if h, err := reconcile.DailyPairs(q, a, b, aligned); err != nil || h.Equal != 6 {
		t.Fatal("无场次时不能假设固定收盘时刻", h, err)
	}
	day, err := q.Calendar.Lookup(q.Dates.Start, q.AsOf)
	if err != nil {
		t.Fatal(err)
	}
	day.Sessions = []calendar.Session{{Kind: calendar.Continuous, Period: model.TimeRange{Start: end.Time().Add(-20 * time.Minute), End: end.Time()}}}
	q.Calendar, err = calendar.New(q.Calendar.Info(), []calendar.Day{day})
	if err != nil {
		t.Fatal(err)
	}
	h, err := reconcile.DailyPairs(q, a, b, aligned)
	if !errors.Is(err, reconcile.ErrUnresolved) || h.Skipped != 1 || h.Equal != 0 || !errors.Is(h.Pairs[0].Issue, model.ErrTimeUncertain) ||
		h.Pairs[0].Left == nil || h.Pairs[0].Left.Status != stock.Provisional {
		t.Error("早于实际末场时应保留原报并跳过", h, err)
	}
	meta := a.Result.Meta
	meta.Collected = &end
	a.Result.Records[0].Meta = &meta
	if h, err = reconcile.DailyPairs(q, a, b, aligned); err != nil || h.Equal != 6 || h.Pairs[0].Left.Status != stock.Provisional {
		t.Fatal("行级时刻恰到末场边界仍保留未定稿", h, err)
	}
}

func TestDailyPairsHaltAndClosure(t *testing.T) {
	for _, status := range []calendar.Status{calendar.Open, calendar.Holiday} {
		t.Run(string(status), func(t *testing.T) {
			q, a, b := pair(t, calendar.Open, status)
			q.Halted = map[model.Date]string{q.Dates.End: "confirmed-halt"}
			stamp, err := model.ParseInstant("2001-01-05T01:00:00Z")
			if err != nil {
				t.Fatal(err)
			}
			a.Result.Meta.Collected, b.Result.Meta.Collected = &stamp, &stamp
			old, previous := reconcile.IndependentDaily(q, a, b)
			h, err := reconcile.DailyPairs(q, a, b, aligned)
			if h.Equal != 6 || old.ComparedDays != 1 {
				t.Fatal("先前开市日仍可单独核对", h, old)
			}
			if status == calendar.Open {
				if err != nil || previous != nil || len(h.Pairs) != 1 || h.Skipped != 0 {
					t.Fatal("开市日有整日停牌依据，两侧无行情", h, err, previous)
				}
				return
			}
			if !errors.Is(previous, reconcile.ErrUnresolved) || !errors.Is(err, reconcile.ErrUnresolved) ||
				len(h.Pairs) != 2 || h.Skipped != 1 || !errors.Is(h.Pairs[1].Issue, calendar.ErrConflict) {
				t.Fatalf("休市日和整日停牌依据矛盾，不能静默忽略。原入口 %v，日线配对 %v，%v", previous, err, h)
			}
		})
	}
}
