package sector_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func number(t *testing.T, raw string, unit model.Unit) *model.Value {
	t.Helper()
	var currency model.Currency
	if unit == model.UnitCurrency {
		currency = model.CurrencyCNY
	}
	v, err := model.ParseValue(raw, unit, currency, "--")
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

// 同一证券在调样日更换代码。每个行情截面均通过实际的来源和快照查询构造。
func rankingData(t *testing.T) (sector.RankingQuery, []flow.OrderFlow) {
	t.Helper()
	ctx := context.Background()
	dates := model.DateRange{Start: before, End: after}
	var days []calendar.Day
	for _, day := range []model.Date{before, "2025-06-07", "2025-06-08", after} {
		status := calendar.Open
		if day > before && day < after {
			status = calendar.Closed
		}
		days = append(days, calendar.Day{Date: day, Status: status, Published: original})
	}
	cal, err := calendar.New(calendar.Info{Market: "CN", Venue: "XSHG", Zone: "Asia/Shanghai", Source: "sample",
		Method: model.MethodCustom, Origin: model.OriginRaw, Dates: dates}, days)
	if err != nil {
		t.Fatal(err)
	}
	f := &sector.RankingFlow{
		Start: before, Selection: guanchao.Selection{Source: "sample-money", Method: model.MethodCustom},
		Publisher: "synthetic", Calendars: map[model.Venue]*calendar.Calendar{"XSHG": cal},
		Definition: flow.OrderDefinition{Band: "大单", Criteria: "示例阈值", Direction: "主动买入减主动卖出",
			Method: "合成算法一", Currency: model.CurrencyCNY, Kind: flow.Estimate},
	}
	q := sector.RankingQuery{Key: fixture().Key, Level: 1, Day: after, Flow: f, AsOf: publication("2025-06-10T16:00:00+08:00").At.Time()}
	var rows []flow.OrderFlow
	for i, day := range []model.Date{before, after} {
		mode := guanchao.Selection{Source: "sample-quotes", Method: model.MethodCustom}
		w := stock.QuoteWindow{Day: day, AsOf: publication(string(day) + "T15:00:00+08:00").At.Time(), Version: "v1"}
		p := model.Publication{Day: day, Zone: "Asia/Shanghai"}
		set := stock.QuoteSet{Venue: "XSHG"}
		var ids []model.InstrumentID
		for j, code := range []string{[]string{"01", "09"}[i], "02"} {
			id := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetStock, Code: code}
			ids = append(ids, id)
			pos := 2*i + j
			set.Rows = append(set.Rows, stock.QuoteObservation{Precision: model.PrecisionDate, QuoteInput: stock.QuoteInput{
				ID: id, Date: day, Basis: stock.Unadjusted, Fields: stock.QuoteFields[model.Value]{
					Last:       number(t, "20", model.UnitCurrency),
					ChangeRate: number(t, []string{"2", "2.0", "0", "-1"}[pos], model.UnitPercent),
				},
			}})
			rows = append(rows, flow.OrderFlow{ID: id, Point: flow.FlowPoint{Date: day}, Frequency: flow.Daily,
				Evidence:   flow.FlowEvidence{Publisher: f.Publisher, Reference: "sample", Version: "v1", Published: p},
				Definition: f.Definition, Amounts: flow.Amounts{ReportedNet: number(t, []string{"8", "4", "7", "-2"}[pos], model.UnitCurrency)},
				Turnover: number(t, []string{"50", "150", "50", "300"}[pos], model.UnitCurrency)})
		}
		source, err := stock.NewQuoteSource(mode.Source, day, w.Version, 1, set)
		if err != nil {
			t.Fatal(err)
		}
		c := guanchao.NewClient()
		if err := source.Register(c); err != nil {
			t.Fatal(err)
		}
		s, err := stock.QuerySnapshot(ctx, c, mode, stock.SnapshotRequest{QuoteWindow: w, IDs: ids})
		if err != nil {
			t.Fatal(err)
		}
		q.Frames = append(q.Frames, sector.RankingFrame{Quotes: s, Published: p, Close: true})
	}
	return q, rows
}

func moneyClient(t *testing.T, rows []flow.OrderFlow) *guanchao.Client {
	t.Helper()
	src, err := flow.NewSecurityFlowSource("sample-money", 1, rows...)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err := src.Register(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRankingRebalanceAndWindow(t *testing.T) {
	q, rows := rankingData(t)
	r, err := read(t, fixture()).Rankings(context.Background(), moneyClient(t, rows), q)
	if err != nil || len(r.Days) != 2 || len(r.Window) != 2 {
		t.Fatal(r, err)
	}
	first, last := r.Days[0].Boards, r.Days[1].Boards
	if first[0].Up != 2 || first[0].Mean.String() != "0.02000000" || len(first[0].Leaders) != 2 ||
		first[0].Samples[0].Instrument.Code != "01" || first[0].Flow.Net.String() != "12" || first[1].Rank != 0 {
		t.Fatal(first)
	}
	if last[0].Down != 1 || last[1].Flat != 1 || last[1].Rank != 1 || last[0].Rank != 2 || len(last[0].Leaders) != 0 ||
		last[1].Samples[0].Instrument.Code != "09" || last[1].Samples[0].Paths[0].Enter.Day != after {
		t.Fatal(last)
	}
	// R 取首日二人、次日一人，Y 只有次日 a。净额排名和份额排名相反。
	a, b := r.Window[0], r.Window[1]
	if a.Members != 3 || a.Matched != 3 || a.Net.String() != "10" || a.Turnover.String() != "500" ||
		a.Share.String() != "0.02000000" || a.NetRank != 1 || a.ShareRank != 2 ||
		b.Matched != 1 || b.Net.String() != "7" || b.Share.String() != "0.14000000" || b.NetRank != 2 ||
		b.ShareRank != 1 || r.Union.Net.String() != "17" {
		t.Fatal(a, b, r.Union)
	}
}

func overlapping() sector.Archive {
	a := fixture()
	a.Key.Kind = sector.Concept
	a.Nodes = append(a.Nodes, sector.Node{Code: "L2", Parent: "R", Level: 2}, sector.Node{Code: "Z", Level: 1})
	enter := a.Rows[0].Enter
	a.Rows = append(a.Rows, sector.Assignment{ID: "a", Code: "L2", Enter: enter},
		sector.Assignment{ID: "b", Code: "Y", Enter: enter}, sector.Assignment{ID: "b", Code: "Z", Enter: enter})
	return a
}

func TestRankingTiesAndOverlap(t *testing.T) {
	q, rows := rankingData(t)
	a := overlapping()
	q.Key = a.Key
	q.Codes = []string{"Z", "Y", "R", "Y"}
	r, err := read(t, a).Rankings(context.Background(), moneyClient(t, rows), q)
	if err != nil {
		t.Fatal(err)
	}
	first, last := r.Days[0].Boards, r.Days[1].Boards
	if len(first[0].Samples) != 2 || first[0].Flow.Net.String() != "12" || first[1].Rank != 1 || first[0].Rank != 1 ||
		last[0].Rank != 1 || last[1].Rank != 1 || last[2].Rank != 3 || last[2].Flow.NetRank != 3 ||
		r.Union.Members != 4 || r.Union.Net.String() != "17" || r.Union.Turnover.String() != "550" {
		t.Fatal(first, last, r.Union)
	}
}

func TestRankingDisjointAndInvalidFlow(t *testing.T) {
	q, rows := rankingData(t)
	q.Frames[0].Quotes.Venues[0].Items[0].Quote.Fields.ChangeRate = nil
	rows[1].Definition.Method = "另一套算法"
	rows[2].Turnover = number(t, "--", model.UnitCurrency)
	rows[3].Turnover = number(t, "0", model.UnitCurrency)
	rows[3].Amounts.ReportedNet = number(t, "0", model.UnitCurrency)
	r, err := read(t, fixture()).Rankings(context.Background(), moneyClient(t, rows), q)
	if !errors.Is(err, model.ErrPartial) {
		t.Fatal(err)
	}
	b := r.Days[0].Boards[0]
	if b.Unpriced != 1 || b.Rank != 0 || b.Flow.QuoteOnly != 1 || b.Flow.FlowOnly != 1 || b.Flow.Matched != 0 ||
		b.Flow.Net != nil || b.Samples[0].QuoteGap != sector.NoRate || !errors.Is(b.Samples[1].FlowErr, flow.ErrFlowMethod) {
		t.Fatal(b, b.Flow)
	}
	a, y := r.Days[1].Boards[0].Flow, r.Days[1].Boards[1].Flow
	if a.Share != nil || a.WithTurnover != 1 || a.Net.Sign() != 0 || a.Turnover.Sign() != 0 || a.ShareRank != 0 ||
		y.Share != nil || y.Turnover != nil || y.NetRank != 1 || y.ShareRank != 0 || r.Union.Share != nil ||
		r.Union.Net.String() != "7" || r.Window[0].NetRank != 0 {
		t.Fatal(a, y, r.Union)
	}
}

func TestRankingHaltsAndGaps(t *testing.T) {
	q, rows := rankingData(t)
	q.Frames[1].Quotes.Venues[0].Items[1].Trading = security.Halted
	q.Frames = q.Frames[1:]
	r, err := read(t, fixture()).Rankings(context.Background(), moneyClient(t, rows[1:3]), q)
	if !errors.Is(err, model.ErrPartial) {
		t.Fatal(err)
	}
	first := r.Days[0].Union
	last := r.Days[1].Union
	if first.Flow.Neither != 1 || first.Flow.FlowOnly != 1 || first.Unpriced != 2 || first.Samples[1].QuoteGap != sector.NoSnapshot ||
		last.Flow.Halted != 1 || last.Flat != 1 || last.Halted != 1 || last.Down != 0 || last.Unpriced != 0 || r.Union.Matched != 1 {
		t.Fatal(first, first.Flow, last)
	}
}

func TestRankingTimeAndVersions(t *testing.T) {
	ctx := context.Background()
	q, rows := rankingData(t)
	d, c := read(t, fixture()), moneyClient(t, rows)
	q.Frames[1].Close = false
	if _, err := d.Rankings(ctx, c, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("盘中不能拼日资金", err)
	}
	q.Frames[1].Close = true
	q.Frames[1].Quotes.Venues[0].Items[0].Quote.Version = "changed"
	if _, err := d.Rankings(ctx, c, q); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("混版", err)
	}
	q.Frames[1].Quotes.Venues[0].Items[0].Quote.Version = "v1"
	q.AsOf = q.Frames[1].Quotes.Window.AsOf
	if _, err := d.Rankings(ctx, c, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("日期级发布不能确定当日已知", err)
	}
	q.AsOf = publication("2025-06-11T08:00:00+08:00").At.Time()
	first, second := fixture(), fixture()
	first.Dates.End = before
	first.Rows = first.Rows[2:]
	second.Key.Version = "v2"
	second.Dates.Start = after
	second.Rows = second.Rows[1:2]
	q.Key.Version = ""
	if _, err := read(t, first, second).Rankings(ctx, c, q); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("版本切换", err)
	}
	q.Flow.Calendars = nil
	if _, err := d.Rankings(ctx, c, q); !errors.Is(err, flow.ErrFlowSchedule) {
		t.Fatal("日历未提供", err)
	}
}

func TestRankingQuotesOnly(t *testing.T) {
	q, _ := rankingData(t)
	q.Flow = nil
	q.Frames = q.Frames[1:]
	f := &q.Frames[0]
	f.Close = false
	f.Quotes.Window.FreshSince = publication("2025-06-09T14:58:00+08:00").At.Time()
	items := f.Quotes.Venues[0].Items
	for i, at := range []string{"14:57", "14:59"} {
		item := items[i].Quote
		item.At = publication("2025-06-09T" + at + ":00+08:00").At
		item.Meta.Precision = model.PrecisionMinute
		item.Freshness = stock.InWindow
	}
	r, err := read(t, fixture()).Rankings(context.Background(), nil, q)
	if !errors.Is(err, model.ErrPartial) || r.Union != nil || r.Days[0].Union.Unpriced != 1 ||
		r.Days[0].Union.Samples[0].QuoteGap != sector.OutOfWindow || r.Days[0].Boards[0].Rank != 1 {
		t.Fatal(r, err)
	}
	q.Codes = []string{"R"}
	r, err = read(t, fixture()).Rankings(context.Background(), nil, q)
	if err != nil || len(r.Days[0].Union.Samples) != 1 || r.Days[0].Union.Down != 1 {
		t.Fatal(r, err)
	}
}

func TestRankingBeforeRoundingAndIncomplete(t *testing.T) {
	q, rows := rankingData(t)
	q.Flow.Start = after
	q.Frames = q.Frames[1:]
	// 两只证券占比都显示为 0.10000000，但第二只未舍入时更大。
	rows[2].Turnover = number(t, "70", model.UnitCurrency)
	rows[3].Amounts.ReportedNet = number(t, "30.0000001", model.UnitCurrency)
	c := moneyClient(t, rows)
	r, err := read(t, fixture()).Rankings(context.Background(), c, q)
	if err != nil || r.Window[0].Share.Cmp(*r.Window[1].Share) != 0 || r.Window[0].ShareRank != 1 || r.Window[1].ShareRank != 2 {
		t.Fatal(r, err)
	}
	a := fixture()
	a.Complete = false
	r, err = read(t, a).Rankings(context.Background(), c, q)
	if !errors.Is(err, model.ErrPartial) || r.Window[0].NetRank != 0 || r.Days[0].Boards[0].Rank != 0 || len(r.Days[0].Issues) == 0 {
		t.Fatal(r, err)
	}
}

// 第二只股票的续页单独返回错误，第一只股票和其余交易日有完整资料。
type rankingFlowPages struct {
	source *flow.SecurityFlowSource
	calls  int
	cause  error
	cancel context.CancelFunc
}

func (p *rankingFlowPages) FetchPage(ctx context.Context, q flow.SecurityFlowRequest, cursor string) (guanchao.Page[flow.OrderFlow], error) {
	p.calls++
	if cursor != "" {
		if p.cancel != nil {
			p.cancel()
		}
		return guanchao.Page[flow.OrderFlow]{}, p.cause
	}
	page, err := p.source.FetchPage(ctx, q, "")
	page.Result.Meta.Method = model.MethodOnline
	if p.calls == 2 {
		page.Next = "more"
	}
	return page, err
}

func TestRankingStopDuringFlowPagination(t *testing.T) {
	for _, tc := range []struct {
		cause  model.ErrorKind
		cancel bool
	}{
		{model.ErrUnauthorized, false}, {model.ErrRateLimited, false}, {model.ErrQuota, true}, {model.ErrNotCovered, false},
	} {
		t.Run(tc.cause.Error(), func(t *testing.T) {
			q, rows := rankingData(t)
			src, err := flow.NewSecurityFlowSource(q.Flow.Selection.Source, 10, rows...)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			detail := errors.New("仅限实际请求的原因")
			p := &rankingFlowPages{source: src, cause: model.NewError(tc.cause, detail)}
			if tc.cancel {
				p.cancel = cancel
			}
			c := guanchao.NewClient()
			q.Flow.Selection.Method = model.MethodOnline
			scopes := []guanchao.Scope{{Market: "CN", Venue: "XSHG", Asset: model.AssetStock, Granularity: "day"}}
			if err := guanchao.Register(c, flow.SecurityFlowEndpoint(), q.Flow.Selection.Source, model.MethodOnline, scopes, p); err != nil {
				t.Fatal(err)
			}
			r, err := read(t, fixture()).Rankings(ctx, c, q)
			stop := tc.cause != model.ErrNotCovered
			if !errors.Is(err, model.ErrPartial) || len(r.Days) != 2 || errors.Is(err, context.Canceled) != tc.cancel || stop && !errors.Is(err, tc.cause) {
				t.Fatalf("分派 %d 次，保留 %d 天，错误 %v", p.calls, len(r.Days), err)
			}
			first, last := r.Days[0].Union, r.Days[1].Union
			if first.Flow.Matched != 1 || first.Flow.QuoteOnly != 1 || first.Flow.Net.String() != "8" || !errors.Is(first.Samples[1].FlowErr, detail) {
				t.Fatal("已核净额、失败对象或原因丢失", first.Flow)
			}
			if !stop {
				if p.calls != 5 || last.Flow.Matched != 2 || last.Flow.Net.String() != "5" {
					t.Fatal("单券缺报不应阻止后续日期", p.calls, last.Flow)
				}
				return
			}
			if p.calls != 3 || last.Flow.Matched != 0 || last.Flow.QuoteOnly != 2 || last.Flow.Net != nil || r.Union.Matched != 1 || r.Union.QuoteOnly != 3 {
				t.Fatal("受限后仍在派发或错误计算覆盖", p.calls, last.Flow, r.Union)
			}
			for _, s := range last.Samples {
				if s.Flow != nil || !errors.Is(s.FlowErr, guanchao.ErrBatchStopped) || !errors.Is(s.FlowErr, tc.cause) || errors.Is(s.FlowErr, detail) {
					t.Fatal("未发送项误记来源详情或缺少停止分类", s.FlowErr)
				}
			}
		})
	}
}
