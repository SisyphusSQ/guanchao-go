package signal_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/signal"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func marketReport() signal.BreadthQuery {
	const day model.Date = "2026-12-31"
	at := limitMust(model.ParseInstant("2026-12-31T14:59:00+08:00"))
	got := limitMust(model.ParseInstant("2026-12-31T15:00:03+08:00"))
	known := limitMust(model.ParseInstant("2026-12-31T09:00:00+08:00"))
	q := signal.BreadthQuery{Rules: signal.CNLimitRules(), AsOf: got.Time(), Calendars: map[model.Venue]*calendar.Calendar{},
		PercentCuts: []model.Decimal{model.DecimalFromInt(-10), model.DecimalFromInt(0), model.DecimalFromInt(10)}}
	cov := func(n int) stock.ReportedCoverage {
		return stock.ReportedCoverage{DenominatorKnown: true, WithinWindow: true, Expected: n, Reported: n, Completeness: model.Complete}
	}
	s := &q.Snapshot
	s.Day, s.MembershipAt, s.Mode, s.MaxAge, s.MaxSpan = day, at.Time(), stock.MarketPool, 2*time.Minute, time.Minute
	s.Batch = stock.ReportedBatch{Source: "sample", Method: model.MethodCustom, Completeness: model.Complete}
	meta := model.Provenance{Source: s.Batch.Source, Method: s.Batch.Method, Origin: model.OriginRaw, Precision: model.PrecisionSecond, Collected: &got, Coverage: model.Coverage{Market: "CN", Dates: &model.DateRange{Start: day, End: day}}}
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		m := stock.ReportedVenue{Venue: venue, First: len(s.Batch.Items), Universe: &model.Result[security.Member]{Meta: meta, Completeness: model.Complete}}
		appendReport := func(code, price, high string, stage signal.LimitStage, trading security.TradingStatus) {
			id := limitID(venue, code)
			risk := security.NoWarning
			if code == "600000" {
				risk = security.BothWarnings
			}
			member := security.Member{Day: day, Instrument: &id, Listed: security.Decision{Status: security.Included}, Trading: trading, Risk: risk}
			m.Universe.Records = append(m.Universe.Records, model.Record[security.Member]{Value: member})
			r := stock.ReportedQuote{ID: id, Version: "one", Date: day, At: &at, Received: got, Zone: "Asia/Shanghai"}
			field := func(n string) *stock.ReportedValue { return (*stock.ReportedValue)(limitValue(n, "CNY")) }
			r.Fields.Last = field(price)
			r.Fields.PreviousClose = field("10")
			if high != "" {
				r.Fields.High = field(high)
			}
			vol := model.DecimalFromInt(100)
			r.Fields.Volume = &stock.ReportedValue{Number: &vol, Unit: model.UnitShare}
			profile := signal.LimitProfile{Class: equity.AShare, Board: signal.LimitMain, Risk: risk, Stage: stage}
			if venue == model.VenueBJSE {
				profile.Board = signal.LimitBeijing
			}
			b := signal.BreadthBasis{ID: id, Day: day, QuoteVersion: r.Version, Profile: profile, Trading: trading, Base: limitValue("10", "CNY"),
				Evidence: signal.LimitEvidence{Version: "profile-v1", Reference: "fixture", Published: model.Publication{At: &known}}}
			if stage == signal.LimitIPOFirst {
				b.Base = nil
				r.Fields.PreviousClose = nil
			}
			q.Bases = append(q.Bases, b)
			local := meta
			s.Batch.Items = append(s.Batch.Items, stock.ReportedItem{ID: id, Status: stock.QuoteReported, Quote: &r, Meta: &local})
		}
		switch venue {
		case model.VenueXSHG:
			appendReport("600000", "10.5", "11", signal.LimitRegular, security.NoHalt)
			appendReport("600001", "11", "11", signal.LimitRegular, security.NoHalt)
		case model.VenueXSHE:
			appendReport("000001", "9", "10", signal.LimitRegular, security.NoHalt)
			appendReport("000002", "10", "10", signal.LimitRegular, security.Halted)
		case model.VenueBJSE:
			appendReport("920001", "10", "", signal.LimitRegular, security.NoHalt)
			appendReport("920002", "14", "", signal.LimitIPOFirst, security.NoHalt)
		}
		m.ReportedCoverage = cov(len(m.Universe.Records))
		s.Venues = append(s.Venues, m)
	}
	s.ReportedCoverage = cov(len(s.Batch.Items))
	return q
}

func TestBreadth(t *testing.T) {
	q := marketReport()
	got, e := signal.AnalyzeBreadth(t.Context(), q)
	if e != nil || got.Expected != 6 || got.Up != 2 || got.Down != 1 || got.Flat != 1 || got.NoBase != 1 || got.Halted != 1 || got.Unrestricted != 1 || got.Limited != 4 ||
		got.AtUpper != 1 || got.AtLower != 1 || got.TouchedUpper != 2 || got.FinalCount != 0 || got.ClosedUpper != 0 || !slices.Equal(got.Buckets, []int{0, 1, 2, 1}) {
		t.Fatal(e, got.BreadthCounts)
	}
	if got.Venues[0].Up != 2 || got.Venues[1].Halted != 1 || got.Venues[2].NoBase != 1 || got.Result.Records[5].Value.Upper.Current != nil {
		t.Fatal(got.Venues)
	}
	v := got.Result.Records[0].Value
	if v.Upper.AtClose != nil || *v.Upper.Current || !*v.Upper.Touched || v.Risk != security.BothWarnings || v.Upper.Price.String() != "11.00" || v.Lower.Touched != nil {
		t.Fatal(v)
	}
}

func TestBreadthUnknown(t *testing.T) {
	q := marketReport()
	q.Bases[0].Profile.Risk = security.NoWarning
	q.Bases[1].Trading = security.IntradayHalt
	q.Snapshot.Batch.Items[2].Quote.At = nil
	q.Snapshot.Batch.Items[4].Quote.Fields.Volume.Number = new(model.Decimal)
	q.Snapshot.Batch.Items[5].Quote.ServiceStale = true
	got, e := signal.AnalyzeBreadth(t.Context(), q)
	if !errors.Is(e, model.ErrPartial) || !errors.Is(e, model.ErrTimeUncertain) || !errors.Is(e, signal.ErrLimitRule) || got.Up != 2 || got.Missing != 2 || got.NoTrade != 1 || got.Halted != 1 || got.Limited != 0 || got.LimitUnknown != 5 || got.WithinWindow {
		t.Fatal(e, got.BreadthCounts)
	}
	// 独立成员证据与报价错位时不能把一个场所的结果计到另一个场所。
	q.Snapshot.Batch.Items[0].ID = q.Snapshot.Batch.Items[2].ID
	if _, e := signal.AnalyzeBreadth(t.Context(), q); !errors.Is(e, model.ErrInvalidResult) {
		t.Fatal(e)
	}
}

func TestBreadthFinal(t *testing.T) {
	q := marketReport()
	b := &q.Bases[0]
	q.Calendars[b.ID.Venue] = limitMust(cn.Plan(b.ID.Venue))
	when := limitMust(model.ParseInstant("2026-12-31T15:00:01+08:00"))
	meta := *q.Snapshot.Batch.Items[0].Meta
	meta.Source = "settled"
	meta.Collected = &when
	money := func(n string) model.Value { return *limitValue(n, "CNY") }
	input := stock.DailyInput{ID: b.ID, Date: b.Day, Basis: stock.Unadjusted, Status: stock.Final, Version: "daily", Open: money("10"), Low: money("10"), High: money("11"), Close: money("11"), Volume: limitShares(100), Amount: money("1050")}
	row := model.Record[stock.DailyBar]{Value: limitMust(stock.NormalizeDaily(input))}
	b.Final = &stock.DailyResult{ExpectedChecked: true, Result: model.Result[stock.DailyBar]{Meta: meta, Completeness: model.Complete, Records: []model.Record[stock.DailyBar]{row}}}
	got, e := signal.AnalyzeBreadth(t.Context(), q)
	if e != nil || got.ClosedUpper != 1 || got.FinalCount != 1 || got.AtUpper != 1 || !*got.Result.Records[0].Value.Upper.AtClose || *got.Result.Records[0].Value.Upper.Current {
		t.Fatal(e, got.BreadthCounts)
	}
	early := limitMust(model.ParseInstant("2026-12-31T14:59:59+08:00"))
	meta.Collected = &early
	b.Final.Result.Records[0].Meta = &meta
	got, e = signal.AnalyzeBreadth(t.Context(), q)
	if !errors.Is(e, model.ErrInvalidTime) || got.ClosedUpper != 0 || got.TouchedUpper != 2 || got.FinalCount != 0 {
		t.Fatal(e, got.BreadthCounts)
	}
}

func TestBreadthIndependentContext(t *testing.T) {
	q := marketReport()
	rows := q.Snapshot.Venues[0].Universe.Records
	rows[0].Value.Board = string(signal.LimitSTAR)
	rows[1].Value.Market = calendar.Closed
	got, e := signal.AnalyzeBreadth(t.Context(), q)
	if !errors.Is(e, signal.ErrLimitRule) || got.Up != 1 || got.Missing != 1 || got.Venues[0].Limited != 0 || got.WithinWindow {
		t.Fatal(e, got.BreadthCounts)
	}
}

func TestBreadthChunkFailure(t *testing.T) {
	for _, cause := range []error{model.ErrRateLimited, model.ErrUnauthorized, guanchao.ErrTruncated} {
		q := marketReport()
		s := &q.Snapshot
		s.Completeness, s.Batch.Completeness, s.WithinWindow = model.Partial, model.Partial, false
		batch := stock.ReportedChunk{Count: s.Expected, Rows: s.Expected, SourceState: model.Partial, Err: cause}
		s.Batch.Chunks = []stock.ReportedChunk{batch}
		got, err := signal.AnalyzeBreadth(t.Context(), q)
		if !errors.Is(err, cause) || !errors.Is(got.Result.Err(), cause) || !errors.Is(err, model.ErrPartial) || got.WithinWindow || got.Up != 2 || got.Expected != 6 || got.Missing != 0 {
			t.Errorf("批次错误 %v 未与实收记录一并保留: %v %#v", cause, err, got.BreadthCounts)
		}
	}
	// 序列化后不含进程内 Err，仍保留批次可公开的失败分类。
	q := marketReport()
	f := model.Failure{Object: "data", Coverage: model.Coverage{Market: model.MarketCN}, Err: model.NewError(model.ErrQuota, nil)}
	q.Snapshot.Batch.Chunks = []stock.ReportedChunk{{Count: 6, Rows: 6, SourceState: model.Partial, Failures: []model.Failure{f}}}
	if _, err := signal.AnalyzeBreadth(t.Context(), q); !errors.Is(err, model.ErrQuota) {
		t.Error(err)
	}
}
