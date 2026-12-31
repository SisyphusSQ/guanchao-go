package flow_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var demo = guanchao.Selection{Source: "synthetic-seats", Method: model.MethodCustom}

func amount(t *testing.T, v string) *model.Value {
	t.Helper()
	a, err := model.ParseValue(v, model.UnitTenThousand, model.CurrencyCNY, "--")
	if err != nil {
		t.Fatal(err)
	}
	return &a
}

func boards(t *testing.T) (flow.LeaderRequest, flow.BoardInput) {
	t.Helper()
	q := flow.LeaderRequest{Dates: model.DateRange{Start: "2000-01-31", End: "2000-01-31"},
		Venue: model.VenueXSHE, AsOf: time.Date(2000, 2, 1, 0, 0, 0, 0, time.UTC)}
	id := model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock, Venue: q.Venue, Code: "SAMPLE"}
	vol, err := model.ParseValue("0.13", model.UnitTenThousandShares, "")
	if err != nil {
		t.Fatal(err)
	}
	b := flow.BoardInput{Key: flow.BoardKey{ID: id, Period: q.Dates, Kind: flow.DailyBoard, Scope: "demo", Currency: model.CurrencyCNY},
		Reason: "原因甲", Published: model.Publication{Day: q.Dates.End, Zone: "Asia/Shanghai"}, Expected: flow.Depth{Buy: 2, Sell: 1},
		TradingAmount: amount(t, "37"), TradingVolume: &vol,
		Seats: []flow.SeatInput{
			{Fact: "f1", Name: "机构专用", Anonymous: true, Kind: flow.Institution, Side: flow.BuySide, Rank: 1, Amounts: flow.Amounts{Buy: amount(t, "2.50")}},
			{Fact: "f2", Name: "机构专用", Anonymous: true, Kind: flow.Institution, Side: flow.BuySide, Rank: 2, Amounts: flow.Amounts{Buy: amount(t, "1"), Sell: amount(t, "0")}},
			{Fact: "f1", Name: "机构专用", Anonymous: true, Kind: flow.Institution, Side: flow.SellSide, Rank: 1, Amounts: flow.Amounts{Sell: amount(t, "2")}},
		}}
	return q, b
}

func registered(t *testing.T, s ...flow.BoardSeries) *guanchao.Client {
	t.Helper()
	c := guanchao.NewClient()
	source, err := flow.NewLeaderSource(demo.Source, 1, s...)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Register(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func series(b ...flow.BoardInput) flow.BoardSeries {
	k := b[0].Key
	return flow.BoardSeries{Venue: k.ID.Venue, Dates: model.DateRange{Start: k.Period.End, End: k.Period.End}, Complete: true, Rows: b}
}

func expect(t *testing.T, d *model.Decimal, want int64) {
	t.Helper()
	if d == nil || d.Cmp(model.DecimalFromInt(want)) != 0 {
		t.Fatalf("得到 %v，希望 %d", d, want)
	}
}

func TestSeatsMarketAndIndividual(t *testing.T) {
	q, b := boards(t)
	first, last, other := b, b, b
	first.Seats = b.Seats[:2]
	last.Seats = b.Seats[2:]
	other.Reason = "原因乙"
	multi := b
	multi.Key.Kind, multi.Key.Period.Start = flow.MultiDayBoard, "2000-01-28"
	second := b
	second.Key.ID.Code = "SECOND"
	second.Seats = []flow.SeatInput{{Fact: "f1", Name: "某营业部", Kind: flow.Branch, Side: flow.BuySide, Rank: 1, Amounts: flow.Amounts{Buy: amount(t, "2")}}}
	second.Expected = flow.Depth{Buy: 1}
	sh := second
	sh.Key.ID.Venue = model.VenueXSHG
	c := registered(t, series(first, other, first, last, multi, second), series(sh),
		flow.BoardSeries{Venue: model.VenueBJSE, Dates: q.Dates, Complete: true})
	*b.Seats[0].Amounts.Buy.Number = model.DecimalFromInt(99)
	q.Venue = ""
	ctx := context.Background()
	all, err := flow.QueryLeaders(ctx, c, demo, q)
	if err != nil || len(all.Venues) != 3 || len(all.Result.Records) != 4 || len(all.Totals) != 2 {
		t.Fatalf("跨市场归并错误 %v", err)
	}
	day := all.Totals[0]
	if day.Board != flow.DailyBoard || day.Events != 3 || day.Seats != 4 || day.KnownDepth || day.Sell.Missing != 2 || day.Net != nil {
		t.Fatal("不能由缺列或多日榜补齐市场汇总")
	}
	expect(t, day.Buy.Known, 75000)
	expect(t, day.TradingAmount.Known, 1110000)
	one, err := flow.QuerySeats(ctx, c, demo, b.Key.ID, q)
	if err != nil || len(one.Result.Records) != 2 || len(one.Duplicates) != 1 || len(one.Totals) != 2 {
		t.Fatalf("单票查询 %v", err)
	}
	for _, r := range one.Result.Records {
		found := false
		for _, a := range all.Result.Records {
			found = found || reflect.DeepEqual(r, a)
		}
		if !found {
			t.Fatal("同标的市场筛选与单票不一致")
		}
	}
	daily := one.Totals[1]
	if daily.Board != flow.DailyBoard || daily.Events != 1 || !daily.KnownDepth || daily.Seats != 2 {
		t.Fatal("多原因或双榜重复计量")
	}
	expect(t, daily.Buy.Known, 35000)
	expect(t, daily.RankedBuy.Known, 35000)
	expect(t, daily.RankedSell.Known, 20000)
	expect(t, daily.Net, 15000)
	row := one.Result.Records[1].Value
	if len(row.Reasons) != 2 || len(row.Seats) != 2 || len(row.Seats[0].Ranks) != 4 || row.Seats[0].Ranks[0].Original.Sell != nil {
		t.Fatal("原因、原榜位、同名匿名事实或原始单边信息丢失")
	}
	expect(t, row.Seats[0].Money.Net, 5000)
	expect(t, row.Seats[1].Money.Sell.Normalized.Number, 0)
	expect(t, row.TradingVolume.Normalized.Number, 1300)
	anonymous := true
	q.Filter = flow.SeatFilter{Reason: "原因乙", Board: flow.DailyBoard, Kind: flow.Institution, Anonymous: &anonymous, Side: flow.BuySide, Rank: 2}
	selected, err := flow.QueryLeaders(ctx, c, demo, q)
	if err != nil || len(selected.Result.Records) != 1 {
		t.Fatalf("榜位筛选错误 %v", err)
	}
	picked := selected.Result.Records[0].Value
	if len(picked.Seats) != 1 || picked.Seats[0].Fact != "f2" || len(picked.Reasons) != 1 || picked.Seats[0].Ranks[0].Number != 2 ||
		selected.Totals[0].RankedSell.Known != nil {
		t.Fatal("筛选改变了原榜或错误补出卖榜")
	}
	expect(t, selected.Totals[0].Net, 10000)
}

func TestRankGapsPartialAndUnknown(t *testing.T) {
	q, b := boards(t)
	b.Expected.Buy = 4
	b.Seats = b.Seats[1:2]
	b.Seats[0].Amounts.Sell = amount(t, "--")
	b.Seats[0].Amounts.ReportedNet = amount(t, "0.2")
	c := registered(t, series(b))
	q.Venue = ""
	r, err := flow.QueryLeaders(context.Background(), c, demo, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnsupported) || !errors.Is(err, flow.ErrRankGap) ||
		r.Result.Validate() != nil || len(r.Result.Records) != 1 || r.Venues[0].Completeness != model.NotCovered {
		t.Fatalf("部分成功或未覆盖证据丢失 %v", err)
	}
	got := r.Result.Records[0].Value
	want := []flow.RankGap{{Side: flow.BuySide, First: 1, Last: 1}, {Side: flow.BuySide, First: 3, Last: 4}, {Side: flow.SellSide, First: 1, Last: 1}}
	if !reflect.DeepEqual(got.Reasons[0].Gaps, want) || r.Totals[0].KnownDepth || r.Totals[0].Sell.Missing != 1 || r.Totals[0].Net != nil {
		t.Fatal("未识别前、中、尾缺行或缺数")
	}
	m := got.Seats[0].Money
	if m.Net != nil || m.Sell.Normalized.Missing != model.MissingPlaceholder {
		t.Fatal("缺失卖出或实报净额不能反推")
	}
	expect(t, m.ReportedNet.Normalized.Number, 2000)
}

func TestSeatFragmentsSameInstant(t *testing.T) {
	q, board := boards(t)
	buy, sell := board, board
	buy.Seats, sell.Seats = board.Seats[:2], board.Seats[2:]
	local, err := model.ParseInstant("2000-01-31T18:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	utc, err := model.ParseInstant("2000-01-31T10:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	buy.Published, sell.Published = model.Publication{At: &local}, model.Publication{At: &utc}
	c := registered(t, series(buy, sell))
	r, err := flow.QueryLeaders(context.Background(), c, demo, q)
	if err != nil || len(r.Result.Records) != 1 {
		t.Fatal(r, err)
	}
	leader := r.Result.Records[0].Value
	if len(leader.Reasons) != 1 || len(leader.Seats) != 2 {
		t.Fatal(leader)
	}
}

func TestConflictingSeatAndLateDisclosure(t *testing.T) {
	q, b := boards(t)
	ctx := context.Background()
	_, bad := boards(t)
	bad.Seats[0].Amounts.Buy = amount(t, "7")
	bad.Published = model.Publication{Day: "2000-02-01", Zone: "Asia/Shanghai"}
	bad.Reason = "另一原因"
	c := registered(t, series(b, bad, bad))
	q.AsOf = time.Date(2000, 1, 31, 12, 0, 0, 0, time.UTC)
	r, err := flow.QuerySeats(ctx, c, demo, b.Key.ID, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Conflicts) != 0 || len(r.Duplicates) != 0 || len(r.Result.Records) != 0 {
		t.Fatal("当天只有日期的公告或未来冲突不能提前进入输出")
	}
	q.AsOf = q.AsOf.Add(4 * time.Hour)
	r, err = flow.QuerySeats(ctx, c, demo, b.Key.ID, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Result.Records) != 1 || len(r.Conflicts) != 0 {
		t.Fatal("应保留仅有的已公开原因")
	}
	q.AsOf = q.AsOf.Add(24 * time.Hour)
	q.Filter.Reason = b.Reason
	r, err = flow.QuerySeats(ctx, c, demo, b.Key.ID, q)
	if !errors.Is(err, flow.ErrBoardConflict) || r.Result.Completeness != model.Failed || len(r.Conflicts) != 1 || len(r.Conflicts[0]) != 2 ||
		len(r.Result.Records) != 0 || len(r.Totals) != 0 || len(r.Duplicates) != 1 {
		t.Fatalf("不能通过原因筛选绕过冲突 %v", err)
	}
}

func TestInvalidEvidenceAndIncompleteSource(t *testing.T) {
	q, b := boards(t)
	_, bad := boards(t)
	bad.Key.ID.Code = "OTHER"
	bad.Seats[0].Amounts.Buy.Currency = model.CurrencyUSD
	_, conflict := boards(t)
	conflict.Key.ID.Code = "OTHER2"
	conflict.Seats[1].Rank = 1
	s := series(b, bad, conflict)
	s.Complete = false
	c := registered(t, s)
	r, err := flow.QueryLeaders(context.Background(), c, demo, q)
	if !errors.Is(err, flow.ErrBoardCoverage) || !errors.Is(err, model.ErrInvalidCurrency) || !errors.Is(err, flow.ErrBoardConflict) ||
		len(r.Invalid) != 1 || len(r.Result.Records) != 1 || r.Result.Completeness != model.Partial || len(r.Conflicts) != 1 {
		t.Fatalf("应保留独立事件与多项异常 %v", err)
	}
	expect(t, r.Totals[0].Buy.Known, 35000)
	q.Dates.Start = "2000-01-28"
	r, err = flow.QueryLeaders(context.Background(), c, demo, q)
	if !errors.Is(err, model.ErrNotCovered) || r.Result.Completeness != model.NotCovered || r.Result.Validate() != nil || r.Result.Empty() {
		t.Fatal("不能把未覆盖当成空榜")
	}
}

func TestInstitutionWindowAndCutoff(t *testing.T) {
	q, b := boards(t)
	at, err := model.ParseInstant("2000-01-31T16:55:22+08:00")
	if err != nil {
		t.Fatal(err)
	}
	b.Published = model.Publication{At: &at}
	b.Key.Kind, b.Key.Period.Start = flow.InstitutionWindow, "2000-01-28"
	b.Seats, b.Expected = nil, flow.Depth{}
	b.Institutions = &flow.Amounts{Buy: amount(t, "0"), Sell: amount(t, "1.23")}
	c := registered(t, series(b))
	ctx := context.Background()
	q.AsOf = at.Time().Add(-time.Nanosecond)
	r, err := flow.QueryLeaders(ctx, c, demo, q)
	if err != nil || !r.Result.Empty() {
		t.Fatal("精确披露之前不应可见")
	}
	q.AsOf = at.Time()
	r, err = flow.QueryLeaders(ctx, c, demo, q)
	if err != nil || len(r.Result.Records) != 1 || len(r.Totals) != 0 || len(r.Result.Records[0].Value.Seats) != 0 {
		t.Fatal("机构另报的汇总不能变成席位")
	}
	expect(t, r.Result.Records[0].Value.Institutions.Net, -12300)
	q.Filter.Kind = flow.Institution
	r, err = flow.QueryLeaders(ctx, c, demo, q)
	if err != nil || !r.Result.Empty() {
		t.Fatal("按席位筛选不得混入机构汇总")
	}
}

func TestSeatsAdmissionPagingAndScope(t *testing.T) {
	q, b := boards(t)
	ctx := context.Background()
	c := guanchao.NewClient(guanchao.WithPageLimit(1))
	source, err := flow.NewLeaderSource(demo.Source, 1, series(b, b))
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Register(c); err != nil {
		t.Fatal(err)
	}
	r, err := flow.QueryLeaders(ctx, c, demo, q)
	if !errors.Is(err, guanchao.ErrPageLimit) || !errors.Is(err, model.ErrPartial) || len(r.Result.Records) != 1 {
		t.Fatalf("续页受限应保留首批 %v", err)
	}
	_, err = flow.QueryLeaders(ctx, c, guanchao.Selection{Source: "s03", Method: model.MethodOnline}, q)
	if !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("未准入内置来源应继续关闭 %v", err)
	}
	if _, err = flow.QuerySeats(ctx, c, demo, model.InstrumentID{}, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("空 ID 不应退化为全市场查询")
	}
	q.Filter.Side = "invalid"
	if _, err = flow.QueryLeaders(ctx, c, demo, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("未知方向不能查全榜")
	}
}

type boardPages func(flow.BoardRequest, string) (guanchao.Page[flow.BoardInput], error)

func (p boardPages) FetchPage(_ context.Context, q flow.BoardRequest, cursor string) (guanchao.Page[flow.BoardInput], error) {
	return p(q, cursor)
}

func TestLeadersStopAfterRestrictedPage(t *testing.T) {
	q, b := boards(t)
	q.Venue = ""
	sel := guanchao.Selection{Source: "example-leaders", Method: model.MethodOnline}
	scopes := []guanchao.Scope{}
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Venue: v, Granularity: "day"})
	}
	for _, kind := range []model.ErrorKind{model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota, model.ErrNotCovered} {
		t.Run(string(kind), func(t *testing.T) {
			var requested []model.Venue
			detail := errors.New("provider detail")
			p := boardPages(func(req flow.BoardRequest, cursor string) (guanchao.Page[flow.BoardInput], error) {
				requested = append(requested, req.Venue)
				var page guanchao.Page[flow.BoardInput]
				if cursor != "" {
					return page, model.NewError(kind, detail)
				}
				page.Result.Meta = model.Provenance{Source: sel.Source, Method: sel.Method, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN, Dates: &req.Dates}}
				page.Result.Completeness = model.Complete
				if req.Venue == b.Key.ID.Venue {
					page.Result.Records = []model.Record[flow.BoardInput]{{Value: b}}
					page.Next = "second"
				}
				return page, nil
			})
			c := guanchao.NewClient()
			if err := guanchao.Register(c, flow.LeadersEndpoint(), sel.Source, sel.Method, scopes, p); err != nil {
				t.Fatal(err)
			}
			out, err := flow.QueryLeaders(t.Context(), c, sel, q)
			if !errors.Is(err, kind) || !errors.Is(err, detail) || !errors.Is(err, model.ErrPartial) || len(out.Venues) != 3 || len(out.Result.Records) != 1 || out.Result.Completeness != model.Partial {
				t.Fatal(requested, err, out.Result)
			}
			last := out.Venues[2]
			if kind == model.ErrNotCovered {
				if len(requested) != 4 || last.Completeness != model.Complete || errors.Is(err, guanchao.ErrBatchStopped) {
					t.Fatal(requested, err)
				}
				return
			}
			if len(requested) != 3 || last.Meta != nil || last.Completeness != model.Failed || len(last.Failures) != 1 {
				t.Fatal(requested, last.Completeness, err)
			}
			f := last.Failures[0]
			if f.Object != string(model.VenueBJSE) || f.Coverage.Dates == nil || *f.Coverage.Dates != q.Dates || !errors.Is(f.Err, guanchao.ErrBatchStopped) || !errors.Is(f.Err, kind) || errors.Is(f.Err, detail) {
				t.Fatal(f, err)
			}
		})
	}
}
