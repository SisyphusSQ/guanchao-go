package stock_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 以下股票池、交易状态与全部行情均为合成输入。
func quoteWindow(t *testing.T) stock.QuoteWindow {
	t.Helper()
	return stock.QuoteWindow{Day: sampleDay, Version: "fixture-1",
		AsOf: moment(t, sampleDay, "10:30").Time(), FreshSince: moment(t, sampleDay, "10:15").Time()}
}

func stockID(venue model.Venue, code string) model.InstrumentID {
	return model.InstrumentID{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Code: code}
}

func observed(t *testing.T, id model.InstrumentID) stock.QuoteObservation {
	t.Helper()
	day := row(sampleDay)
	prev, change, rate := num(1300, model.UnitCent, model.CurrencyCNY), num(-50, model.UnitCent, model.CurrencyCNY), num(-385, model.UnitBasisPoint, "")
	upper, pe := num(0, model.UnitCent, model.CurrencyCNY), num(-4, model.UnitRatio, "")
	at, collected := moment(t, sampleDay, "10:15"), moment(t, sampleDay, "10:30")
	d := 15 * time.Minute
	return stock.QuoteObservation{QuoteInput: stock.QuoteInput{ID: id, Date: sampleDay, Basis: stock.Unadjusted, At: &at, Lot: day.Lot,
		Fields: stock.QuoteFields[model.Value]{Last: &day.Close, PreviousClose: &prev, Open: &day.Open, High: &day.High, Low: &day.Low,
			Volume: &day.Volume, Amount: &day.Amount, Turnover: day.Turnover, Change: &change, ChangeRate: &rate, UpperLimit: &upper, PETTM: &pe}},
		Delay: &d, Collected: &collected, Precision: model.PrecisionSecond}
}

func quoteClient(t *testing.T, sets ...stock.QuoteSet) (*guanchao.Client, guanchao.Selection) {
	t.Helper()
	q := quoteWindow(t)
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	src, err := stock.NewQuoteSource(sel.Source, q.Day, q.Version, 1, sets...)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err = src.Register(c); err != nil {
		t.Fatal(err)
	}
	return c, sel
}

func TestQuotesOneAndMany(t *testing.T) {
	ctx := context.Background()
	a, b := stockID("XSHE", "a"), stockID("XSHE", "b")
	first, second := observed(t, a), observed(t, b)
	past, collected := moment(t, "2000-01-28", "15:00"), moment(t, sampleDay, "10:16")
	second.Date, second.At, second.Collected, second.Delay = "2000-01-28", &past, &collected, nil
	c, sel := quoteClient(t, stock.QuoteSet{Venue: a.Venue, Rows: []stock.QuoteObservation{first, second}})
	*first.Fields.Last.Number = model.DecimalFromInt(0)
	*first.Delay = 0
	w := quoteWindow(t)
	one, err := stock.QueryQuote(ctx, c, sel, a, w)
	if err != nil || one.Quoted != 1 {
		t.Fatal(err)
	}
	v := one.Venues[0].Items[0].Quote
	if v.Freshness != stock.InWindow || v.Delivery != stock.Delayed || *v.Meta.Delay != 15*time.Minute ||
		v.Fields.UpperLimit.Normalized.Number.Sign() != 0 || v.Fields.LowerLimit != nil || v.Meta.Source != sel.Source {
		t.Fatal("延迟、限制价或来源丢失")
	}
	for _, tc := range []struct {
		f    *model.Conversion
		want string
	}{
		{v.Fields.Last, "12.50"}, {v.Fields.Volume, "800"}, {v.Fields.Amount, "10000"}, {v.Fields.Change, "-0.50"},
		{v.Fields.ChangeRate, "-0.0385"}, {v.Fields.Turnover, "0.0250"}, {v.Fields.PETTM, "-4"},
	} {
		if got := tc.f.Normalized.Number.String(); got != tc.want {
			t.Errorf("got %s want %s", got, tc.want)
		}
	}
	if v.Fields.Volume.Spec.Multiplier.String() != "200" || v.Fields.Volume.Source.Unit != model.UnitLot {
		t.Fatal("缺换算依据")
	}
	many, err := stock.QuerySnapshot(ctx, c, sel, stock.SnapshotRequest{QuoteWindow: w, IDs: []model.InstrumentID{b, a, b}})
	if err != nil || many.Expected != 2 || many.Quoted != 2 || many.Delayed != 1 || many.Stale != 1 ||
		!reflect.DeepEqual(v, many.Venues[0].Items[1].Quote) || many.Venues[0].Items[0].Quote.Delivery != stock.DelayUnknown ||
		!many.QuoteTimes.Earliest.Equal(past.Time()) || !many.QuoteTimes.Latest.Equal(v.At.Time()) ||
		!many.CollectionTimes.Earliest.Equal(collected.Time()) || !many.CollectionTimes.Latest.Equal(v.Meta.Collected.Time()) {
		t.Fatalf("同版本或时间范围失真 %v %+v", err, many.QuoteCoverage)
	}
	w.FreshSince, w.AsOf = moment(t, sampleDay, "15:00").Time(), moment(t, sampleDay, "15:01").Time()
	late, err := stock.QueryQuote(ctx, c, sel, a, w)
	if err != nil || late.Stale != 1 || late.Delayed != 1 {
		t.Fatal("收盘后盘中价不能当最新", err)
	}
	w.Version = "other"
	if _, err := stock.QueryQuote(ctx, c, sel, a, w); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	if _, err := stock.QueryQuote(ctx, c, guanchao.Selection{Source: "s01", Method: model.MethodOnline}, a, w); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestQuoteFailuresAndEvidence(t *testing.T) {
	w := quoteWindow(t)
	a, b, d, e := stockID("XSHG", "a"), stockID("XSHG", "b"), stockID("XSHG", "d"), stockID("XSHG", "e")
	v, other, wrong, absent := observed(t, a), observed(t, a), observed(t, b), observed(t, d)
	other.Fields.LowerLimit = &model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Missing: model.MissingPlaceholder}
	wrong.Lot = nil
	absent.QuoteInput = stock.QuoteInput{ID: d, Date: w.Day, Basis: stock.Unadjusted, NoQuote: true,
		Fields: stock.QuoteFields[model.Value]{LowerLimit: other.Fields.LowerLimit}}
	c, sel := quoteClient(t, stock.QuoteSet{Venue: a.Venue, Rows: []stock.QuoteObservation{v, v, other, wrong, absent}})
	s, err := stock.QuerySnapshot(context.Background(), c, sel, stock.SnapshotRequest{QuoteWindow: w, IDs: []model.InstrumentID{a, b, d, e}})
	var field *stock.QuoteFieldError
	if !errors.Is(err, guanchao.ErrKeyConflict) || !errors.Is(err, stock.ErrDuplicateQuote) || !errors.Is(err, model.ErrPartial) ||
		!errors.Is(err, model.ErrMissingMultiplier) || !errors.Is(err, stock.ErrMissingQuote) || !errors.As(err, &field) || field.Field != "volume" {
		t.Fatal(err)
	}
	items := s.Venues[0].Items
	if s.Expected != 4 || s.Quoted != 0 || s.Failed != 2 || s.Absent != 1 || s.Missing != 1 || items[0].Quote != nil ||
		len(items[0].Conflicts) != 2 || len(items[0].Repeats) != 1 || items[2].Quote.Fields.LowerLimit.Source.Missing != model.MissingPlaceholder ||
		items[3].Trading != security.TradingUnknown {
		t.Fatalf("异常归类不正确 %+v", s.QuoteCoverage)
	}
}

func TestQuoteValuationUnits(t *testing.T) {
	id := request().ID
	query := func(v stock.QuoteObservation) (stock.Snapshot, error) {
		c, sel := quoteClient(t, stock.QuoteSet{Venue: id.Venue, Rows: []stock.QuoteObservation{v}})
		return stock.QueryQuote(context.Background(), c, sel, id, quoteWindow(t))
	}
	v := observed(t, id)
	pb, change, turnover := num(12, model.UnitRatio, ""), num(-3, model.UnitPercent, ""), num(5, model.UnitPercent, "")
	v.Fields.PB, v.Fields.ChangeRate, v.Fields.Turnover = &pb, &change, &turnover
	out, err := query(v)
	if err != nil {
		t.Fatal(err)
	}
	got := out.Venues[0].Items[0].Quote.Fields
	if got.PB.Normalized.Number.String() != "12" || got.ChangeRate.Normalized.Number.String() != "-0.03" || got.Turnover.Normalized.Number.String() != "0.05" {
		t.Fatal("估值保留倍数，涨跌幅和换手率应按百分数转换")
	}
	for _, name := range []string{"pe_ttm", "pb"} {
		for _, unit := range []model.Unit{model.UnitPercent, model.UnitBasisPoint} {
			bad := v
			multiple := num(12, unit, "")
			if name == "pe_ttm" {
				bad.Fields.PETTM = &multiple
			} else {
				bad.Fields.PB = &multiple
			}
			result, err := query(bad)
			var field *stock.QuoteFieldError
			if !errors.Is(err, model.ErrUnitMismatch) || !errors.As(err, &field) || field.Field != name || result.Quoted != 0 {
				t.Errorf("误标的倍数 %s %s 未准确报错: %v", name, unit, err)
			}
		}
	}
}

func TestQuoteTimeAndUnits(t *testing.T) {
	id := request().ID
	w := quoteWindow(t)
	v := observed(t, id)
	v.At, v.Precision, v.Delay = nil, model.PrecisionDate, new(time.Duration)
	volume := num(2, model.UnitTenThousandShares, "")
	v.Fields.Volume, v.Lot = &volume, nil
	c, sel := quoteClient(t, stock.QuoteSet{Venue: id.Venue, Rows: []stock.QuoteObservation{v}})
	unknown, err := stock.QueryQuote(context.Background(), c, sel, id, w)
	if err != nil || unknown.QuoteTimes.Count != 0 || unknown.CollectionTimes.Count != 1 {
		t.Fatal("缺少报价时点不能拿采集时间补齐", err)
	}
	got := unknown.Venues[0].Items[0].Quote
	if got.Freshness != stock.FreshnessUnknown || got.Delivery != stock.NoDelay || got.Fields.Volume.Normalized.Number.String() != "20000" {
		t.Fatal("时间精度、声明延迟或万股换算错误")
	}
	for name, tc := range map[string]func(*stock.QuoteObservation){
		"future":        func(v *stock.QuoteObservation) { *v.At = moment(t, sampleDay, "10:31") },
		"zone":          func(v *stock.QuoteObservation) { v.Date = "2000-01-30" },
		"currency":      func(v *stock.QuoteObservation) { v.Fields.Amount.Currency = model.CurrencyHKD },
		"basis":         func(v *stock.QuoteObservation) { v.Basis = stock.Adjusted },
		"contradiction": func(v *stock.QuoteObservation) { v.NoQuote = true; v.At = nil },
	} {
		t.Run(name, func(t *testing.T) {
			v := observed(t, id)
			tc(&v)
			c, sel := quoteClient(t, stock.QuoteSet{Venue: id.Venue, Rows: []stock.QuoteObservation{v}})
			out, err := stock.QueryQuote(context.Background(), c, sel, id, w)
			if !errors.Is(err, model.ErrData) || out.Failed != 1 || out.Quoted != 0 {
				t.Fatal(err)
			}
		})
	}
}

type quotePages func(stock.QuoteRequest, string) (guanchao.Page[stock.QuoteInput], error)

func (p quotePages) FetchPage(_ context.Context, q stock.QuoteRequest, cursor string) (guanchao.Page[stock.QuoteInput], error) {
	return p(q, cursor)
}

func TestQuoteContinuation(t *testing.T) {
	w := quoteWindow(t)
	a, b := stockID("XSHE", "a"), stockID("XSHE", "b")
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	for _, tc := range []struct {
		name   string
		want   error
		quoted int
	}{
		{"repeat", stock.ErrDuplicateQuote, 1}, {"transport", model.ErrTransport, 1},
		{"changed", guanchao.ErrSnapshotChanged, 1}, {"wrong_version", guanchao.ErrSnapshotChanged, 1}, {"cut", guanchao.ErrTruncated, 2},
		{"limit", guanchao.ErrPageLimit, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := quotePages(func(q stock.QuoteRequest, cursor string) (guanchao.Page[stock.QuoteInput], error) {
				var page guanchao.Page[stock.QuoteInput]
				page.Result.Meta = model.Provenance{Source: sel.Source, Method: sel.Method, Origin: model.OriginRaw, Precision: model.PrecisionSecond,
					Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: q.Day, End: q.Day}}}
				page.Result.Completeness = model.Complete
				id := a
				page.Info.Snapshot = "pinned"
				if cursor == "" {
					page.Next = "next"
				} else {
					id = b
					switch tc.name {
					case "limit":
						id = a
						page.Next = cursor + "-again"
					case "repeat":
						id = a
					case "transport":
						return guanchao.Page[stock.QuoteInput]{}, model.ErrTransport
					case "changed":
						page.Info.Snapshot = "other"
					case "cut":
						page.Info.Truncated = true
					}
				}
				v := observed(t, id)
				v.Version = q.Version
				if tc.name == "wrong_version" && cursor != "" {
					v.Version = "different"
				}
				page.Result.Records = []model.Record[stock.QuoteInput]{{Value: v.QuoteInput}}
				return page, nil
			})
			c := guanchao.NewClient(guanchao.WithPageLimit(2))
			scope := guanchao.Scope{Market: model.MarketCN, Venue: a.Venue, Asset: a.Asset, Granularity: "snapshot"}
			if err := guanchao.Register(c, stock.SnapshotEndpoint(), sel.Source, sel.Method, []guanchao.Scope{scope}, provider); err != nil {
				t.Fatal(err)
			}
			s, err := stock.QuerySnapshot(context.Background(), c, sel, stock.SnapshotRequest{QuoteWindow: w, IDs: []model.InstrumentID{a, b}})
			if !errors.Is(err, model.ErrPartial) || !errors.Is(err, tc.want) || s.Quoted != tc.quoted || s.Completeness != model.Partial {
				t.Fatalf("%v %+v", err, s.QuoteCoverage)
			}
			if tc.name == "transport" && s.Failed != 1 || tc.name == "repeat" && s.Missing != 1 {
				t.Errorf("丢失中断或缺报证据 %+v", s.QuoteCoverage)
			}
			if tc.name == "limit" && (!errors.Is(err, stock.ErrDuplicateQuote) || s.Failed != 1) {
				t.Errorf("超预算重放不能丢失已读证据或将未读范围视为缺报")
			}
		})
	}
}

func quoteUniverse(t *testing.T, ids ...model.InstrumentID) *security.Universe {
	t.Helper()
	pub := model.Publication{Day: "2000-01-01", Zone: "Asia/Shanghai"}
	dates := model.DateRange{Start: sampleDay, End: sampleDay}
	var directories []security.Snapshot
	var venues []*security.Halts
	for _, venue := range []model.Venue{"XSHG", "XSHE", "BJSE"} {
		scope := security.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock}
		snapshot := security.Snapshot{Scope: scope, Dates: dates, Published: pub, Complete: true}
		var listings []security.Timeline
		var statuses []security.HaltTimeline
		for _, id := range ids {
			if venue != id.Venue {
				continue
			}
			k := security.ID(id.Code)
			snapshot.Entries = append(snapshot.Entries, security.Entry{ID: k, Instrument: id})
			listings = append(listings, security.Timeline{ID: k, Scope: scope, Listings: []security.Period[security.Listing]{
				{Key: "listed", Dates: dates, Published: pub, Value: security.Listed}}})
			v := security.Halt{Status: security.NoHalt}
			if k == "halt" {
				v = security.Halt{Status: security.Halted, Reason: "合成停牌"}
			}
			statuses = append(statuses, security.HaltTimeline{ID: k, Scope: scope, Periods: []security.Period[security.Halt]{
				{Key: "state", Dates: dates, Published: pub, Value: v}}})
		}
		if len(snapshot.Entries) == 0 {
			continue
		}
		directories = append(directories, snapshot)
		history, err := security.NewHistory("fixtures", listings)
		if err != nil {
			t.Fatal(err)
		}
		cal, err := calendar.New(calendar.Info{Market: scope.Market, Venue: venue, Zone: pub.Zone, Dates: dates, Source: "fixtures", Method: model.MethodCustom, Origin: model.OriginRaw},
			[]calendar.Day{{Date: sampleDay, Status: calendar.Open, Published: pub, Sessions: []calendar.Session{{Kind: calendar.Continuous, Period: model.TimeRange{
				Start: moment(t, sampleDay, "09:00").Time(), End: moment(t, sampleDay, "11:30").Time()}}}}})
		if err != nil {
			t.Fatal(err)
		}
		h, err := security.NewHalts("fixtures", cal, history, statuses)
		if err != nil {
			t.Fatal(err)
		}
		venues = append(venues, h)
	}
	d, err := security.NewDirectory("fixtures", directories)
	if err != nil {
		t.Fatal(err)
	}
	u, err := security.NewUniverse("fixtures", d, venues...)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestQuoteAllVenues(t *testing.T) {
	a, b, h, j := stockID("XSHG", "sh"), stockID("XSHE", "sz"), stockID("XSHE", "halt"), stockID("BJSE", "bj")
	extra := stockID("XSHE", "other")
	noQuote := stock.QuoteObservation{QuoteInput: stock.QuoteInput{ID: h, Date: sampleDay, Basis: stock.Unadjusted, NoQuote: true}}
	sh := stock.QuoteSet{Venue: a.Venue, Rows: []stock.QuoteObservation{observed(t, a)}}
	sz := stock.QuoteSet{Venue: b.Venue, Rows: []stock.QuoteObservation{observed(t, b), noQuote}}
	bj := stock.QuoteSet{Venue: j.Venue, Rows: []stock.QuoteObservation{observed(t, j)}}
	q := stock.SnapshotRequest{QuoteWindow: quoteWindow(t), Universe: quoteUniverse(t, a, b, h, j)}
	ctx := context.Background()
	c, sel := quoteClient(t, sh, sz)
	s, err := stock.QuerySnapshot(ctx, c, sel, q)
	if !errors.Is(err, model.ErrUnsupported) || !errors.Is(err, model.ErrPartial) || !s.DenominatorKnown || !s.AllMarkets || s.Expected != 4 ||
		s.Quoted != 2 || s.Absent != 1 || s.Uncovered != 1 || s.Venues[2].Expected != 1 || s.Venues[2].Completeness != model.NotCovered ||
		s.Venues[1].Items[0].Trading != security.Halted || s.Venues[1].Items[0].Status != stock.QuoteAbsent {
		t.Fatalf("%v %+v", err, s.QuoteCoverage)
	}
	c, sel = quoteClient(t, sh, sz, bj)
	all, err := stock.QuerySnapshot(ctx, c, sel, q)
	if err != nil || all.Completeness != model.Complete || all.Delayed != 3 || all.Absent != 1 {
		t.Fatalf("%v %+v", err, all.QuoteCoverage)
	}
	q.Universe = quoteUniverse(t, a, b, h)
	sz.Rows = append(sz.Rows, observed(t, extra))
	c, sel = quoteClient(t, sh, sz, bj)
	partial, err := stock.QuerySnapshot(ctx, c, sel, q)
	if !errors.Is(err, model.ErrPartial) || partial.DenominatorKnown || partial.Expected != 3 || partial.Quoted != 2 ||
		len(partial.Venues[1].Unmatched) != 1 || partial.Venues[2].DenominatorKnown || len(partial.Venues[2].Unmatched) != 1 {
		t.Fatalf("未知分母与额外返回: %v %+v", err, partial.QuoteCoverage)
	}
}

func TestOwnQuoteEnvironments(t *testing.T) {
	id := stockID(model.VenueXSHE, "000001")
	w := quoteWindow(t)
	sel := guanchao.Selection{Source: "owned", Method: model.MethodCustom}
	src, err := stock.NewQuoteSource(sel.Source, w.Day, w.Version, 1, stock.QuoteSet{Venue: id.Venue, Rows: []stock.QuoteObservation{observed(t, id)}})
	if err != nil {
		t.Fatal(err)
	}
	q := stock.QuoteRequest{Day: w.Day, Venue: id.Venue, Version: w.Version, IDs: []model.InstrumentID{id}}
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	for _, tc := range []struct {
		name    string
		allowed guanchao.Environment
		ok      bool
	}{
		{"old_local", 0, false},
		{"no_schedule", guanchao.Server | guanchao.Offline, false},
		{"authorized", env, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := guanchao.NewClient(guanchao.WithEnvironment(env))
			var err error
			if tc.allowed == 0 {
				err = src.Register(c)
			} else {
				err = src.RegisterFor(c, tc.allowed)
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, ep := range []*guanchao.Endpoint[stock.QuoteRequest, stock.QuoteInput]{stock.QuoteEndpoint(), stock.SnapshotEndpoint()} {
				r, queryErr := guanchao.Query(t.Context(), c, ep, sel, q)
				if !tc.ok {
					if !errors.Is(queryErr, model.ErrUnsupported) || len(r.Records) != 0 {
						t.Fatal(r, queryErr)
					}
					continue
				}
				if queryErr != nil || len(r.Records) != 1 || r.Records[0].Value.ID != id {
					t.Fatal(r, queryErr)
				}
			}
		})
	}
}

func TestSnapshotSourceStops(t *testing.T) {
	ids := []model.InstrumentID{stockID("XSHG", "a"), stockID("XSHE", "b"), stockID("BJSE", "c")}
	scopes := make([]guanchao.Scope, len(ids))
	for i, id := range ids {
		scopes[i] = guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"}
	}
	for _, tc := range []struct {
		method model.Method
		kind   model.ErrorKind
		stop   bool
	}{
		{model.MethodOnline, model.ErrUnauthorized, true},
		{model.MethodOnline, model.ErrRateLimited, true},
		{model.MethodOnline, model.ErrQuota, true},
		{model.MethodOnline, model.ErrNotCovered, false},
		{model.MethodCustom, model.ErrUnauthorized, false},
	} {
		t.Run(string(tc.method)+"-"+string(tc.kind), func(t *testing.T) {
			sel := guanchao.Selection{Source: "sample-snapshot", Method: tc.method}
			first := errors.New("source detail")
			var calls []model.Venue
			p := quotePages(func(q stock.QuoteRequest, _ string) (guanchao.Page[stock.QuoteInput], error) {
				calls = append(calls, q.Venue)
				var page guanchao.Page[stock.QuoteInput]
				if q.Venue == model.VenueXSHE {
					return page, model.NewError(tc.kind, first)
				}
				v := observed(t, q.IDs[0])
				v.Version = q.Version
				page.Result = model.Result[stock.QuoteInput]{Completeness: model.Complete,
					Meta: model.Provenance{Source: sel.Source, Method: sel.Method, Origin: model.OriginRaw, Precision: model.PrecisionSecond,
						Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: q.Day, End: q.Day}}},
					Records: []model.Record[stock.QuoteInput]{{Value: v.QuoteInput}}}
				return page, nil
			})
			c := guanchao.NewClient()
			if err := guanchao.Register(c, stock.SnapshotEndpoint(), sel.Source, sel.Method, scopes, p); err != nil {
				t.Fatal(err)
			}
			s, err := stock.QuerySnapshot(t.Context(), c, sel, stock.SnapshotRequest{QuoteWindow: quoteWindow(t), IDs: ids})
			if !errors.Is(err, tc.kind) || !errors.Is(err, model.ErrPartial) || !errors.Is(err, first) || len(s.Venues) != 3 || s.Expected != 3 || s.Venues[0].Quoted != 1 {
				t.Fatal(err, calls, s.QuoteCoverage)
			}
			last := s.Venues[2]
			if !tc.stop {
				if len(calls) != 3 || last.Quoted != 1 || errors.Is(err, guanchao.ErrBatchStopped) {
					t.Fatal(err, calls, last.QuoteCoverage)
				}
				return
			}
			if len(calls) != 2 || s.Quoted != 1 || s.Failed != 2 || last.Failed != 1 || len(last.Failures) != 1 || last.Items[0].ID != ids[2] {
				t.Fatal(err, calls, s.QuoteCoverage)
			}
			skipped := last.Failures[0].Err
			if !errors.Is(skipped, guanchao.ErrBatchStopped) || !errors.Is(skipped, tc.kind) || errors.Is(skipped, first) || errors.Is(s.Venues[1].Failures[0].Err, guanchao.ErrBatchStopped) {
				t.Fatal("未发项不得继承前一请求的原始错误", skipped)
			}
		})
	}
}
