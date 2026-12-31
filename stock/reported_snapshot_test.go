package stock_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

type reportedPool struct {
	rows  []stock.ReportedQuote
	calls int
	total *int
}

var reportSelection = guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}

func rawReports(rows ...stock.ReportedQuote) guanchao.Page[stock.ReportedQuote] {
	var page guanchao.Page[stock.ReportedQuote]
	page.Result.Meta = model.Provenance{Source: reportSelection.Source, Method: reportSelection.Method, Coverage: model.Coverage{Market: model.MarketCN}, Origin: model.OriginRaw, Precision: model.PrecisionSecond}
	page.Result.Completeness = model.Complete
	for _, q := range rows {
		meta := page.Result.Meta
		meta.Collected = &q.Received
		page.Result.Records = append(page.Result.Records, model.Record[stock.ReportedQuote]{Value: q, Meta: &meta})
	}
	return page
}

func (s *reportedPool) FetchPage(context.Context, []model.InstrumentID, string) (guanchao.Page[stock.ReportedQuote], error) {
	s.calls++
	page := rawReports(s.rows...)
	page.Info.Total = s.total
	return page, nil
}

func report(t *testing.T, id model.InstrumentID, stamp, received string) stock.ReportedQuote {
	t.Helper()
	at := moment(t, sampleDay, stamp)
	n := model.DecimalFromInt(10)
	q := stock.ReportedQuote{ID: id, Version: "fixture-1", Date: sampleDay, Zone: "Asia/Shanghai", At: &at, Received: moment(t, sampleDay, received)}
	q.Fields.Last = &stock.ReportedValue{Number: &n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
	return q
}

func TestMarketPoolCoverage(t *testing.T) {
	a, b, h, j := stockID("XSHG", "sh"), stockID("XSHE", "sz"), stockID("XSHE", "halt"), stockID("BJSE", "bj")
	qa, qb, qh, qj := report(t, a, "10:29", "10:30"), report(t, b, "10:28", "10:30"), report(t, h, "10:29", "10:30"), report(t, j, "10:29", "10:30")
	qa.Session = "halted" // 和独立资料对应不同标的，不能互相代替。
	zero := model.DecimalFromInt(0)
	qb.Fields.Volume = &stock.ReportedValue{Number: &zero, Unit: model.UnitShare}
	p := &reportedPool{rows: []stock.ReportedQuote{qb, qj, qh, qa}}
	c := guanchao.NewClient()
	scopes := []guanchao.Scope{{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}}
	if err := guanchao.Register(c, stock.ReportedMarketEndpoint(), reportSelection.Source, reportSelection.Method, scopes, p); err != nil {
		t.Fatal(err)
	}
	q := stock.ReportedSnapshotRequest{Universe: quoteUniverse(t, a, b, h, j), MembershipAt: quoteWindow(t).AsOf, Mode: stock.MarketPool, MaxAge: 2 * time.Minute, MaxSpan: time.Minute}
	r, err := stock.QueryReportedSnapshot(t.Context(), c, reportSelection, q)
	if err != nil || p.calls != 1 || !r.WithinWindow || !r.DenominatorKnown || r.Expected != 4 || r.Reported != 4 || r.Halted != 1 || r.ZeroVolume != 1 || r.Venues[1].Halted != 1 || r.Venues[0].Halted != 0 || r.Venues[0].ReportedHalted != 1 || r.Venues[1].First != 1 || r.CollectionSpan != 0 || r.QuoteSpan != time.Minute || len(r.Batch.Chunks) != 1 || r.Batch.Items[0].ID != a {
		t.Fatal(err, r.ReportedCoverage)
	}
	q.MaxSpan = time.Minute - time.Nanosecond
	r, err = stock.QueryReportedSnapshot(t.Context(), c, reportSelection, q)
	if err != nil || r.Completeness != model.Complete || r.WithinWindow || !r.ExceedsSpan || r.Stale != 0 {
		t.Fatal(err, r.ReportedCoverage)
	}

	changed := qb
	changed.Session = "other"
	qh.Fields.Last = &stock.ReportedValue{Missing: model.MissingEmpty, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
	qh.At = nil
	p.rows = []stock.ReportedQuote{qa, qa, qb, changed, qh}
	r, err = stock.QueryReportedSnapshot(t.Context(), c, reportSelection, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, guanchao.ErrKeyConflict) || !errors.Is(err, stock.ErrMissingQuote) || r.NoLast != 1 || r.Halted != 1 || r.FreshnessUnknown != 1 || r.Repeats != 1 || r.Conflicts != 1 || r.Missing != 1 || r.Failed != 1 || r.Reported != 2 || r.Venues[2].Missing != 1 || r.WithinWindow {
		t.Fatal(err, r.ReportedCoverage)
	}

	// 缺北市目录，即使额外收到该市场一条行情也不增加已核实分母。
	q.Universe = quoteUniverse(t, a, b, h)
	p.rows = []stock.ReportedQuote{qa, qb, qj}
	r, err = stock.QueryReportedSnapshot(t.Context(), c, reportSelection, q)
	if !errors.Is(r.Venues[2].PoolErr, model.ErrNotCovered) || !errors.Is(err, model.ErrProtocol) || r.DenominatorKnown || r.Venues[2].PoolErr == nil || r.Venues[2].Expected != 0 || r.Venues[2].Completeness != model.NotCovered || r.Expected != 3 || len(r.Batch.Chunks[0].Failures) != 1 || r.WithinWindow {
		t.Fatal(err, r.ReportedCoverage)
	}
}

func TestMarketPoolQuoteDay(t *testing.T) {
	a, b, j := stockID("XSHG", "sh"), stockID("XSHE", "sz"), stockID("BJSE", "bj")
	p := &reportedPool{rows: []stock.ReportedQuote{report(t, a, "10:29", "10:30"), report(t, b, "10:29", "10:30"), report(t, j, "10:29", "10:30")}}
	yesterday := moment(t, "2000-01-30", "10:30")
	p.rows[0].At = &yesterday
	c := guanchao.NewClient()
	scopes := []guanchao.Scope{{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}}
	if err := guanchao.Register(c, stock.ReportedMarketEndpoint(), reportSelection.Source, reportSelection.Method, scopes, p); err != nil {
		t.Fatal(err)
	}
	// 即使允许 24 小时跨度，和业务日矛盾的时刻也不能作为今日时效证据。
	q := stock.ReportedSnapshotRequest{Universe: quoteUniverse(t, a, b, j), MembershipAt: quoteWindow(t).AsOf, Mode: stock.MarketPool, MaxAge: 24 * time.Hour, MaxSpan: 24 * time.Hour}
	r, err := stock.QueryReportedSnapshot(t.Context(), c, reportSelection, q)
	if err != nil || r.Completeness != model.Complete || r.WithinWindow || r.FreshnessUnknown != 1 || r.Venues[0].WithinWindow || !r.Venues[1].WithinWindow || !r.Venues[2].WithinWindow {
		t.Fatal(err, r.ReportedCoverage)
	}
}

func TestMarketBatchDeadlineAndSkew(t *testing.T) {
	a, b, j := stockID("XSHG", "sh"), stockID("XSHE", "sz"), stockID("BJSE", "bj")
	c := guanchao.NewClient()
	calls := 0
	var scopes []guanchao.Scope
	for _, id := range []model.InstrumentID{a, b, j} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: id.Venue, Asset: model.AssetStock, Granularity: "snapshot"})
	}
	f := reportedSource(func(id model.InstrumentID, _ string) (guanchao.Page[stock.ReportedQuote], error) {
		calls++
		clock := "10:20"
		if id == a {
			clock = "10:11"
		}
		return rawReports(report(t, id, "10:10", clock)), nil
	})
	if err := guanchao.Register(c, stock.ReportedQuoteEndpoint(), reportSelection.Source, reportSelection.Method, scopes, f); err != nil {
		t.Fatal(err)
	}
	q := stock.ReportedSnapshotRequest{Universe: quoteUniverse(t, a, b, j), MembershipAt: quoteWindow(t).AsOf, Mode: stock.MarketBatches, MaxAge: 5 * time.Minute, MaxSpan: time.Minute, MaxBatches: 2}
	r, err := stock.QueryReportedSnapshot(t.Context(), c, reportSelection, q)
	if !errors.Is(err, stock.ErrSnapshotBudget) || !errors.Is(err, model.ErrQuota) || calls != 0 || r.Skipped != 3 || r.Expected != 3 || r.WithinWindow {
		t.Fatal(err, r.ReportedCoverage)
	}
	q.MaxBatches = 3
	r, err = stock.QueryReportedSnapshot(t.Context(), c, reportSelection, q)
	if err != nil || calls != 3 || r.WithinWindow || !r.ExceedsSpan || r.QuoteSpan != 0 || r.CollectionSpan != 9*time.Minute || r.Stale != 3 || r.Venues[0].Stale != 1 || len(r.Batch.Chunks) != 3 {
		t.Fatal(err, r.ReportedCoverage)
	}
	sel := guanchao.Selection{Source: "ashareapi", Method: model.MethodOnline}
	if _, err = stock.QueryReportedSnapshot(t.Context(), c, sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestPoolTotalAffectsEachVenue(t *testing.T) {
	ids := []model.InstrumentID{stockID("XSHG", "sh"), stockID("XSHE", "sz"), stockID("BJSE", "bj")}
	q := stock.ReportedSnapshotRequest{Universe: quoteUniverse(t, ids...), MembershipAt: quoteWindow(t).AsOf, Mode: stock.MarketPool, MaxAge: time.Minute}
	for _, total := range []int{2, 4} {
		p := &reportedPool{total: &total}
		for _, id := range ids {
			p.rows = append(p.rows, report(t, id, "10:29", "10:30"))
		}
		want := error(model.ErrProtocol)
		if total == 4 {
			// 行数足够但去重后只有三只。不能靠重复的沪市行凑齐来源承诺。
			p.rows = append(p.rows, p.rows[0])
			want = guanchao.ErrTruncated
		}
		c := guanchao.NewClient()
		scopes := []guanchao.Scope{{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}}
		if err := guanchao.Register(c, stock.ReportedMarketEndpoint(), reportSelection.Source, reportSelection.Method, scopes, p); err != nil {
			t.Fatal(err)
		}
		r, err := stock.QueryReportedSnapshot(t.Context(), c, reportSelection, q)
		if !errors.Is(err, want) || r.Completeness != model.Partial || r.WithinWindow || r.Reported != 3 {
			t.Fatal(total, err, r.ReportedCoverage)
		}
		for _, m := range r.Venues {
			if m.Completeness != model.Partial || m.WithinWindow || m.Reported != 1 {
				t.Errorf("total=%d venue=%s state=%s within=%t", total, m.Venue, m.Completeness, m.WithinWindow)
			}
		}
	}
}
