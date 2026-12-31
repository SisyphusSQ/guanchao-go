package stock_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func events(t *testing.T) stock.EventSeries {
	t.Helper()
	w := stock.EventWindow{ID: request().ID, Day: sampleDay, Version: "synthetic-1",
		Times: model.TimeRange{Start: moment(t, sampleDay, "09:30").Time(), End: moment(t, sampleDay, "15:01").Time()}}
	return stock.EventSeries{Window: w, PageSize: 1, Precision: model.PrecisionSecond}
}

func stamp(t *testing.T, seq uint64, hhmm string) stock.Event {
	t.Helper()
	w := events(t).Window
	return stock.Event{ID: w.ID, Day: w.Day, Version: w.Version, Sequence: seq, At: moment(t, w.Day, hhmm), Basis: stock.Unadjusted}
}

func syntheticLevel(i int, price int64) stock.LevelInput {
	p, n := num(price, model.UnitCent, model.CurrencyCNY), num(1, model.UnitLot, "")
	return stock.LevelInput{Rank: i, Price: &p, Quantity: &n}
}

func eventClient(t *testing.T, s interface{ Register(*guanchao.Client) error }, options ...guanchao.Option) (*guanchao.Client, guanchao.Selection) {
	t.Helper()
	c := guanchao.NewClient(options...)
	if err := s.Register(c); err != nil {
		t.Fatal(err)
	}
	return c, guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
}

func TestBookDepthAndSides(t *testing.T) {
	ctx := context.Background()
	series := events(t)
	five := stock.BookInput{Event: stamp(t, 1, "09:30"), Depth: 5, Lot: row(sampleDay).Lot}
	// 不同帧可能有相同的报价时刻，翻页和去重必须以源序号区分。
	one := stock.BookInput{Event: stamp(t, 2, "09:30"), Depth: 5, Lot: five.Lot}
	for i := 5; i >= 1; i-- {
		five.Bids = append(five.Bids, syntheticLevel(i, 1200-int64(i)))
		five.Asks = append(five.Asks, syntheticLevel(i, 1200+int64(i)))
		one.Bids = append(one.Bids, stock.LevelInput{Rank: i, Empty: true})
	}
	one.Asks = five.Asks
	s, err := stock.NewBookSource("synthetic", series, []stock.BookInput{five, one})
	if err != nil {
		t.Fatal(err)
	}
	c, sel := eventClient(t, s)
	*five.Asks[0].Quantity.Number = model.DecimalFromInt(0)
	q := stock.BookRequest{EventWindow: series.Window, Depth: 5, Expected: &stock.SequenceRange{First: 1, Last: 2}}
	out, err := stock.QueryBook(ctx, c, sel, q)
	if err != nil || len(out.Result.Records) != 2 {
		t.Fatal(err)
	}
	a, b := out.Result.Records[0].Value, out.Result.Records[1].Value
	if a.Sequence != 1 || b.Sequence != 2 || !a.At.Time().Equal(b.At.Time()) {
		t.Fatal("同一报价时刻的两帧未按源序号保留")
	}
	if a.Bids.Available != 5 || a.Asks.Available != 5 || a.Bids.Levels[0].Price.Normalized.Number.String() != "11.99" ||
		a.Asks.Levels[4].Quantity.Normalized.Number.String() != "200" || a.Asks.Levels[4].Quantity.Spec == nil ||
		b.Bids.Available != 0 || b.Asks.Available != 5 || b.Bids.Levels[0].State != stock.LevelEmpty || b.Bids.Levels[0].Price != nil {
		t.Fatal("五档或单侧价量丢失")
	}
	data, err := json.Marshal(out.Result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded model.Result[stock.Book]
	if err = json.Unmarshal(data, &decoded); err != nil || !reflect.DeepEqual(decoded.Records[1].Value, b) {
		t.Fatal("空档往返失败", err)
	}

	sparse := stock.BookInput{Event: stamp(t, 0, "09:30"), Depth: 3, Lot: row(sampleDay).Lot,
		Bids: []stock.LevelInput{syntheticLevel(1, 1300), syntheticLevel(3, 1200)}, Asks: []stock.LevelInput{syntheticLevel(1, 1400)}}
	s, err = stock.NewBookSource("synthetic", series, []stock.BookInput{sparse})
	if err != nil {
		t.Fatal(err)
	}
	c, sel = eventClient(t, s)
	q.Expected = nil
	out, err = stock.QueryBook(ctx, c, sel, q)
	var issue *stock.EventError
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, stock.ErrBookDepth) || !errors.As(err, &issue) || issue.Rank != 2 || issue.Side != "bid" {
		t.Fatal(err)
	}
	side := out.Result.Records[0].Value.Bids
	if side.Levels[1].State != stock.LevelMissing || side.Levels[1].Price != nil || side.Levels[2].Rank != 3 || side.Levels[2].State != stock.LevelQuoted ||
		side.Levels[4].State != stock.LevelUnavailable || side.Available != 2 {
		t.Fatal("缺档被压缩或填零")
	}
}

func syntheticTrade(t *testing.T, seq uint64) stock.TradeInput {
	t.Helper()
	amount := num(5000, model.UnitCurrency, model.CurrencyCNY)
	return stock.TradeInput{Event: stamp(t, seq, "09:30"), Grain: stock.TradeGrain{Kind: stock.Tick},
		Price: num(1250, model.UnitCent, model.CurrencyCNY), Volume: num(2, model.UnitLot, ""), Amount: &amount, Lot: row(sampleDay).Lot}
}

func queryTrades(t *testing.T, series stock.EventSeries, q stock.TradeRequest, rows ...stock.TradeInput) (stock.TradeResult, error) {
	t.Helper()
	src, err := stock.NewTradeSource("synthetic", series, q.Grain, rows)
	if err != nil {
		t.Fatal(err)
	}
	c, sel := eventClient(t, src)
	return stock.QueryTrades(context.Background(), c, sel, q)
}

// 模拟只在首页承诺唯一业务键总数的外部来源。
type countedEvents[Q, I any] struct {
	source guanchao.Provider[Q, I]
	total  int
}

func (p countedEvents[Q, I]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[I], error) {
	page, err := p.source.FetchPage(ctx, q, cursor)
	if cursor == "" {
		page.Info.Total = &p.total
	}
	return page, err
}

func TestIntradayReportedTotal(t *testing.T) {
	s := events(t)
	ctx := context.Background()
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	scope := guanchao.Scope{Market: s.Window.ID.Market, Venue: s.Window.ID.Venue, Asset: model.AssetStock, Granularity: "trade"}
	a, b := syntheticTrade(t, 31), syntheticTrade(t, 52)
	grain := stock.TradeGrain{Kind: stock.Grouped}
	a.Grain, b.Grain, a.Count, b.Count = grain, grain, 2, 3
	source, err := stock.NewTradeSource(sel.Source, s, grain, []stock.TradeInput{a, b, b})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		total int
		want  error
	}{{2, nil}, {3, guanchao.ErrTruncated}, {1, model.ErrProtocol}} {
		c := guanchao.NewClient()
		p := countedEvents[stock.TradeRequest, stock.TradeInput]{source, tc.total}
		if err := guanchao.Register(c, stock.TradeEndpoint(), sel.Source, sel.Method, []guanchao.Scope{scope}, p); err != nil {
			t.Fatal(err)
		}
		q := stock.TradeRequest{EventWindow: s.Window, Grain: grain}
		got, err := stock.QueryTrades(ctx, c, sel, q)
		if !errors.Is(err, tc.want) || !errors.Is(got.Result.Err(), tc.want) ||
			len(got.Result.Records) != 2 || len(got.Duplicates) != 1 || len(got.SequenceGaps) != 0 {
			t.Fatal("同秒分笔须按源序号核唯一条数", tc.total, err)
		}
		if tc.want != nil && (!errors.Is(err, model.ErrPartial) || got.Result.Completeness != model.Partial) {
			t.Fatal("数量不符仍须保留已知成交并报告部分结果", err)
		}
	}
	empty := []stock.LevelInput{{Rank: 1, Empty: true}}
	frame := stock.BookInput{Event: stamp(t, 1, "09:30"), Depth: 1, Bids: empty, Asks: empty}
	books, err := stock.NewBookSource(sel.Source, s, []stock.BookInput{frame, frame})
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	scope.Granularity = "snapshot"
	p := countedEvents[stock.BookRequest, stock.BookInput]{books, 2}
	if err := guanchao.Register(c, stock.BookEndpoint(), sel.Source, sel.Method, []guanchao.Scope{scope}, p); err != nil {
		t.Fatal(err)
	}
	got, err := stock.QueryBook(ctx, c, sel, stock.BookRequest{EventWindow: s.Window, Depth: 1})
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrNotCovered) || len(got.Result.Records) != 1 {
		t.Fatal("盘口重放不能掩盖缺帧", err)
	}
}

func TestTradeOrderAndEvidence(t *testing.T) {
	s := events(t)
	a, b := syntheticTrade(t, 1), syntheticTrade(t, 2)
	b.Direction = stock.Uptick
	q := stock.TradeRequest{EventWindow: s.Window, Grain: a.Grain, Expected: &stock.SequenceRange{First: 1, Last: 2}}
	out, err := queryTrades(t, s, q, b, a, b)
	if err != nil || len(out.Result.Records) != 2 || len(out.Duplicates) != 1 || !out.OutOfOrder {
		t.Fatal(err)
	}
	u, v := out.Result.Records[0].Value, out.Result.Records[1].Value
	if u.Sequence != 1 || v.Sequence != 2 || !u.At.Time().Equal(v.At.Time()) || u.Direction != stock.DirectionUnknown ||
		v.Direction != stock.Uptick || v.Volume.Normalized.Number.String() != "400" {
		t.Fatal("同秒或方向证据失真")
	}
	more := b
	more.Direction = stock.BuyerInitiated
	bad, err := queryTrades(t, s, q, a, b, more)
	if !errors.Is(err, guanchao.ErrKeyConflict) || len(bad.Conflicts) != 1 || len(bad.Conflicts[0]) != 2 || len(bad.Result.Records) != 1 {
		t.Fatal("冲突未保留", err)
	}
	b.At = moment(t, sampleDay, "13:01")
	q.Expected = &stock.SequenceRange{First: 1, Last: 5}
	b.Sequence = 4
	s.Gaps = []model.TimeRange{{Start: moment(t, sampleDay, "10:00").Time(), End: moment(t, sampleDay, "10:05").Time()}}
	gap, err := queryTrades(t, s, q, a, b)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, stock.ErrSequenceGap) || !errors.Is(err, stock.ErrEventGap) ||
		!reflect.DeepEqual(gap.SequenceGaps, []stock.SequenceRange{{First: 2, Last: 3}, {First: 5, Last: 5}}) ||
		len(gap.Result.Records) != 2 || !gap.Result.Failures[0].Coverage.Times.End.Equal(s.Gaps[0].End) {
		t.Fatal(err)
	}
	s.Gaps, q.Expected = nil, nil
	if sparse, err := queryTrades(t, s, q, a, b); err != nil || sparse.Expected != nil || len(sparse.SequenceGaps) != 0 {
		t.Fatal("误判午间或稀疏序号", err)
	}
	src, err := stock.NewTradeSource("synthetic", s, q.Grain, []stock.TradeInput{a, b})
	if err != nil {
		t.Fatal(err)
	}
	c, sel := eventClient(t, src, guanchao.WithPageLimit(1))
	page, err := stock.QueryTrades(context.Background(), c, sel, q)
	if !errors.Is(err, guanchao.ErrPageLimit) || !errors.Is(err, model.ErrPartial) || len(page.Result.Records) != 1 {
		t.Fatal(err)
	}
}

func TestTradeGrainsAndBoundaries(t *testing.T) {
	s := events(t)
	a, b := syntheticTrade(t, 1), syntheticTrade(t, 2)
	q := stock.TradeRequest{EventWindow: s.Window, Grain: stock.TradeGrain{Kind: stock.TimeSlice, Interval: 3 * time.Second}}
	a.Grain, b.Grain = q.Grain, q.Grain
	b.At = moment(t, sampleDay, "09:31")
	out, err := queryTrades(t, s, q, a, b)
	if err != nil || out.Result.Records[0].Value.Grain != q.Grain {
		t.Fatal("分笔缺少间隔", err)
	}
	early := s
	early.Collected = &b.At
	if pending, err := queryTrades(t, early, q, a, b); !errors.Is(err, stock.ErrSliceBoundary) || pending.Result.Completeness != model.Partial {
		t.Fatal("尚未结束的分笔不能用于全天比较", err)
	}
	q.Times.Start = q.Times.Start.Add(time.Second)
	left, err := queryTrades(t, s, q, a, b)
	if !errors.Is(err, stock.ErrSliceBoundary) || len(left.Result.Records) != 1 || left.Result.Records[0].Value.Sequence != 2 {
		t.Fatal(err)
	}
	q.Times.Start = s.Window.Times.Start
	q.Times.End = b.At.Time().Add(time.Second)
	right, err := queryTrades(t, s, q, a, b)
	if !errors.Is(err, stock.ErrSliceBoundary) || len(right.Result.Records) != 1 || right.Result.Records[0].Value.Sequence != 1 {
		t.Fatal(err)
	}
	q.Times = s.Window.Times
	b.At = a.At
	if _, err := queryTrades(t, s, q, a, b); !errors.Is(err, stock.ErrSliceBoundary) {
		t.Fatal("时间片重叠", err)
	}
	q.Grain = stock.TradeGrain{Kind: stock.Grouped}
	a.Grain, a.Count = q.Grain, 3
	aggregate, err := queryTrades(t, s, q, a)
	if err != nil || aggregate.Result.Records[0].Value.Count != 3 {
		t.Fatal(err)
	}
	src, err := stock.NewTradeSource("synthetic", s, q.Grain, []stock.TradeInput{a})
	if err != nil {
		t.Fatal(err)
	}
	c, sel := eventClient(t, src)
	q.Grain = stock.TradeGrain{Kind: stock.Tick}
	if _, err := stock.QueryTrades(context.Background(), c, sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("分笔被当成真实逐笔")
	}
	if _, err := stock.NewTradeSource("synthetic", s, q.Grain, []stock.TradeInput{a}); !errors.Is(err, stock.ErrTradeGrain) {
		t.Fatal(err)
	}
	if _, err := stock.QueryTrades(context.Background(), c, guanchao.Selection{Source: "s02", Method: model.MethodOnline}, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("不能启用受限逐笔")
	}
	minutes, err := stock.NewBarSource(sel.Source, stock.BarSeries{ID: q.ID, Period: stock.Minute1,
		Dates: model.DateRange{Start: q.Day, End: q.Day}, Rows: []stock.BarInput{minute(t, "09:31", 1200)}})
	if err != nil {
		t.Fatal(err)
	}
	c, sel = eventClient(t, minutes)
	if _, err := stock.QueryTrades(context.Background(), c, sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("只有分钟线时不能产生逐笔")
	}
}

func TestTradeDayTotals(t *testing.T) {
	s := events(t)
	a, b := syntheticTrade(t, 1), syntheticTrade(t, 2)
	q := stock.TradeRequest{EventWindow: s.Window, Grain: a.Grain, Expected: &stock.SequenceRange{First: 1, Last: 2}}
	ticks, err := queryTrades(t, s, q, a, a, b)
	if err != nil {
		t.Fatal(err)
	}
	dates := model.DateRange{Start: q.Day, End: q.Day}
	src, err := stock.NewDailySource("synthetic", stock.DailySeries{ID: q.ID, Dates: dates, Rows: []stock.DailyInput{row(q.Day)}})
	if err != nil {
		t.Fatal(err)
	}
	c, sel := eventClient(t, src)
	daily, err := stock.QueryDaily(context.Background(), c, sel, stock.DailyRequest{ID: q.ID, Dates: dates})
	if err != nil {
		t.Fatal(err)
	}
	terms := stock.TradeDayTerms{FullDay: q.Times, Reference: "synthetic-all"}
	same, err := stock.CompareTradeDay(ticks, daily, terms)
	if err != nil || same.Volume.Intraday.String() != "800" || same.Volume.Difference.Sign() != 0 || same.Amount.Difference.Sign() != 0 {
		t.Fatal(err)
	}
	t.Run("provider_partial_amount", func(t *testing.T) {
		// 上游已将查询标为部分失败。即便原因也含缺额，仍不能拿来核对全天股数。
		incomplete := ticks
		incomplete.Result.Completeness = model.Partial
		incomplete.Result.Failures = []model.Failure{{
			Coverage: ticks.Result.Meta.Coverage, Err: model.NewError(model.ErrData, stock.ErrMissingAmount),
		}}
		got, err := stock.CompareTradeDay(incomplete, daily, terms)
		if !errors.Is(err, stock.ErrTradeDayTerms) || !errors.Is(err, stock.ErrMissingAmount) || got.DailySource.Source != "" {
			t.Fatal("来源查询失败时不能返回股数差", err)
		}
	})
	t.Run("preserve_reported_precision", func(t *testing.T) {
		// 表格内保存的尾数可能小于公布的金额精度。对账保留原差，显示精度由调用方决定。
		last := syntheticTrade(t, 2)
		n, err := model.ParseDecimal("5000.0000000000001")
		if err != nil {
			t.Fatal(err)
		}
		last.Amount.Number = &n
		precise, err := queryTrades(t, s, q, a, last)
		if err != nil {
			t.Fatal(err)
		}
		diff, err := stock.CompareTradeDay(precise, daily, terms)
		if err != nil || diff.Amount == nil || diff.Amount.Difference.String() != "0.0000000000001" {
			t.Fatal("成交金额尾差丢失", err)
		}
	})
	sparse := q
	sparse.Expected = nil
	other := b
	other.Sequence = 12
	filtered, err := queryTrades(t, s, sparse, a, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stock.CompareTradeDay(filtered, daily, terms); !errors.Is(err, stock.ErrTradeDayTerms) {
		t.Fatal("未知记录总数不能声称全天可比", err)
	}
	count := 2
	inventory := terms
	inventory.Total = &count
	if _, err := stock.CompareTradeDay(filtered, daily, inventory); err != nil {
		t.Fatal(err)
	}
	count = 3
	if _, err := stock.CompareTradeDay(filtered, daily, inventory); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	b.Volume = num(399, model.UnitShare, "")
	*b.Amount = num(498750, model.UnitCent, model.CurrencyCNY)
	ticks, err = queryTrades(t, s, q, a, b)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := stock.CompareTradeDay(ticks, daily, terms)
	if err != nil || diff.Volume.Difference.String() != "-1" || diff.Amount.Difference.String() != "-12.50" {
		t.Fatal(err)
	}
	b.Amount = nil
	ticks, err = queryTrades(t, s, q, a, b)
	if err != nil {
		t.Fatal(err)
	}
	partial, err := stock.CompareTradeDay(ticks, daily, terms)
	if !errors.Is(err, stock.ErrMissingAmount) || !errors.Is(err, model.ErrPartial) || partial.MissingAmounts != 1 || partial.Amount != nil ||
		partial.Volume.Difference.String() != "-1" {
		t.Fatal(err)
	}
	notFull := terms
	notFull.FullDay.Start = notFull.FullDay.Start.Add(time.Minute)
	if _, err := stock.CompareTradeDay(ticks, daily, notFull); !errors.Is(err, stock.ErrTradeDayTerms) {
		t.Fatal(err)
	}
	missing, _ := queryTrades(t, s, q, a)
	if _, err := stock.CompareTradeDay(missing, daily, terms); !errors.Is(err, stock.ErrSequenceGap) {
		t.Fatal(err)
	}
	daily.Result.Records[0].Value.Status = stock.Provisional
	if _, err := stock.CompareTradeDay(ticks, daily, terms); !errors.Is(err, stock.ErrTradeDayTerms) {
		t.Fatal(err)
	}
}
