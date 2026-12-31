package news_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/news"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func directory(t *testing.T, other security.ID) *security.Directory {
	t.Helper()
	scope := security.Scope{Market: "CN", Venue: "XSHE", Asset: model.AssetStock}
	rows := []security.Entry{}
	for code, id := range map[string]security.ID{"001A": "A", "001B": other} {
		rows = append(rows, security.Entry{ID: id, Instrument: model.InstrumentID{Market: "CN", Venue: scope.Venue, Asset: scope.Asset, Code: code}})
	}
	d, err := security.NewDirectory("own-dir", []security.Snapshot{{
		Scope: scope, Dates: model.DateRange{Start: "2025-07-01", End: "2025-07-03"}, Published: model.Publication{Day: "2025-06-01", Zone: "Asia/Shanghai"}, Complete: true, Entries: rows,
	}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestStockLinksAndPendingPage(t *testing.T) {
	ctx := context.Background()
	a, b := article("A", "02T00:00:00"), article("B", "01T23:59:59")
	a.Links = []news.Link{{Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "001A"}, Day: "2025-07-02"}}
	b.Links = []news.Link{{Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "001B"}, Day: "2025-07-01"}}
	s := archive(a, b)
	s.Feed.Kind = news.Stock
	idx := read(t, directory(t, "B"), s)
	q := request(s)
	q.Security = "B"
	out, err := guanchao.Query(ctx, client(t, idx), news.StockEndpoint(), selection, q)
	if err != nil || len(out.Records) != 1 || out.Records[0].Value.Origin.ID != b.Origin.ID {
		t.Fatal(out, err)
	}
	out.Records[0].Value.Links[0].Day = "2025-07-02"
	q.Security = ""
	first, err := idx.Changes(ctx, q, news.Checkpoint{})
	if err != nil || !first.More {
		t.Fatal(first, err)
	}
	if _, err = read(t, directory(t, "new-id"), s).Changes(ctx, q, first.Checkpoint); !errors.Is(err, guanchao.ErrSnapshotChanged) {
		t.Fatal(err)
	}
	last, err := idx.Changes(ctx, q, first.Checkpoint)
	if err != nil || last.More || last.Result.Records[0].Value.Links[0].Day != b.Links[0].Day {
		t.Fatal(last, err)
	}
}

func TestBroadcastAndPublication(t *testing.T) {
	ctx := context.Background()
	e := article("show", "02T00:00:00")
	e.BroadcastDay = "2025-07-01"
	e.Origin.Published = model.Publication{Day: "2025-07-02", Zone: "Asia/Shanghai"}
	a := archive(e)
	a.Feed.Kind = news.Program
	q := request(a)
	q.BroadcastDates = &model.DateRange{Start: e.BroadcastDay, End: e.BroadcastDay}
	idx := read(t, nil, a)
	q.AsOf = instant("02T20:00:00").Time()
	out, err := idx.Lookup(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || out.Empty() || len(out.Records) != 0 {
		t.Fatal(out, err)
	}
	q.AsOf = q.Times.End
	out, err = guanchao.Query(ctx, client(t, idx), news.ProgramEndpoint(), selection, q)
	if err != nil || len(out.Records) != 1 || out.Records[0].Value.BroadcastDay == out.Records[0].Value.Origin.Published.Day {
		t.Fatal(out, err)
	}
	q.Times.Start = instant("02T07:00:00").Time()
	if _, err = idx.Lookup(ctx, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestEmptyDeniedAndInterrupted(t *testing.T) {
	ctx := context.Background()
	empty := archive([]news.Entry{}...)
	q := request(empty)
	out, err := read(t, nil, empty).Lookup(ctx, q)
	if err != nil || !out.Empty() {
		t.Fatal(out, err)
	}
	for _, tc := range []struct {
		status news.Status
		cause  error
	}{
		{news.Denied, model.ErrUnauthorized}, {news.Interrupted, model.ErrTransport}, {news.Truncated, guanchao.ErrTruncated},
	} {
		a := empty
		a.Status = tc.status
		out, err = read(t, nil, a).Lookup(ctx, q)
		if !errors.Is(err, tc.cause) || out.Empty() {
			t.Fatal(tc, out, err)
		}
	}
	q.Feed.Language = "en"
	out, err = read(t, nil, empty).Lookup(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || out.Empty() {
		t.Fatal(out, err)
	}
}

func TestDuplicatePagesAndInterruption(t *testing.T) {
	x, y := article("x", "01T02:00:00"), article("y", "02T02:00:00")
	a, b := archive(x), archive(x, y)
	total := 3
	b.Total = &total
	ctx := context.Background()
	idx := read(t, nil, a, b)
	q := request(a)
	c := client(t, idx)
	p, err := guanchao.QueryPage(ctx, c, news.FlashEndpoint(), selection, q, "")
	if err != nil || p.Next == "" || *p.Info.Total != 2 {
		t.Fatal(p, err)
	}
	out, err := guanchao.Query(ctx, c, news.FlashEndpoint(), selection, q)
	if !errors.Is(err, guanchao.ErrTruncated) || len(out.Records) != 2 {
		t.Fatal(out, err)
	}
	mutated := q
	mutated.Feed.Channel = "换栏目"
	if _, err = guanchao.QueryPage(ctx, c, news.FlashEndpoint(), selection, mutated, p.Next); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
}

func TestInterruptedWindowCountsDistinctVersions(t *testing.T) {
	ctx := context.Background()
	x := article("x", "01T02:00:00")
	first, interrupted := archive(x), archive(x, x)
	interrupted.Status = news.Interrupted
	for _, total := range []int{1, 2} {
		interrupted.Total = &total
		idx := read(t, nil, first, interrupted)
		out, err := guanchao.Query(ctx, client(t, idx), news.FlashEndpoint(), selection, request(first))
		if len(out.Records) != 1 || !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrTransport) {
			t.Fatal(total, out, err)
		}
		if errors.Is(err, guanchao.ErrTruncated) != (total == 2) {
			t.Fatal("中断窗口内仅有一个不同版本", total, err)
		}
	}
}

func TestUnknownFieldsAndHistory(t *testing.T) {
	for _, raw := range []string{`[{"Rows":[{"Transcript":"private"}]}]`, `[{"Rows":[{"Body":"private"}]}]`, `[{"Rows":[{"Title":"private","title":"other"}]}]`} {
		if _, err := news.Read("own", strings.NewReader(raw), nil); !errors.Is(err, model.ErrParse) || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
	a, b := article("a", "01T09:00:00"), article("b", "01T09:00:00")
	a.Action, a.Previous = news.Correction, b.Origin.ID
	b.Action, b.Previous = news.Correction, a.Origin.ID
	raw, err := json.Marshal([]news.Archive{archive(a, b)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = news.Read("own", bytes.NewReader(raw), nil); !errors.Is(err, model.ErrData) {
		t.Fatal("循环引用", err)
	}
}

func TestUnknownTimeInEachWindow(t *testing.T) {
	x := article("x", "01T10:00:00")
	x.Origin.Published = model.Publication{}
	a, b := archive(x), archive(x, x)
	a.Times.End = instant("02T00:00:00").Time()
	b.Times.Start = a.Times.End
	r, err := read(t, nil, a, b).Lookup(context.Background(), request(b))
	if !errors.Is(err, model.ErrTimeUncertain) || r.Empty() || len(r.Records) > 0 {
		t.Fatal(r, err)
	}
}

func TestFeedEnvironments(t *testing.T) {
	flash := archive(article("F", "02T08:00:00"))
	stocks := archive(article("S", "02T08:00:00"))
	stocks.Feed.Kind = news.Stock
	stocks.Rows[0].Links = []news.Link{{Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "001A"}, Day: "2025-07-02"}}
	policy := laws()
	idx := read(t, directory(t, "B"), flash, stocks, policy)
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := idx.RegisterFlashFor(c, env); err != nil {
		t.Fatal(err)
	}
	if err := idx.RegisterStockFor(c, env&^guanchao.Scheduled); err != nil {
		t.Fatal(err)
	}
	if err := idx.RegisterPolicy(c); err != nil {
		t.Fatal(err)
	}
	r, err := guanchao.Query(t.Context(), c, news.FlashEndpoint(), selection, request(flash))
	if err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	for ep, a := range map[*guanchao.Endpoint[news.Query, news.Item]]news.Archive{news.StockEndpoint(): stocks, news.PolicyEndpoint(): policy} {
		got, err := guanchao.Query(t.Context(), c, ep, selection, request(a))
		if !errors.Is(err, model.ErrUnsupported) || len(got.Records) != 0 {
			t.Fatalf("%s: %v %v", a.Feed.Kind, got, err)
		}
	}
}

// 同一关联在一个窗口内缺失一次即可，但不能掩盖其他窗口的同一缺口。
func TestStockLinkFailureWindows(t *testing.T) {
	row := func(id, at string) news.Entry {
		e := article(id, at)
		for _, code := range []string{"001A", "001X"} {
			e.Links = append(e.Links, news.Link{Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetStock, Code: code}, Day: "2025-07-01"})
		}
		return e
	}
	am := archive(row("a", "01T09:00:00"), row("b", "01T10:00:00"))
	pm := archive(row("c", "01T15:00:00"))
	am.Feed.Kind, pm.Feed.Kind = news.Stock, news.Stock
	noon := instant("01T12:00:00").Time()
	am.Times = model.TimeRange{Start: instant("01T08:00:00").Time(), End: noon}
	pm.Times = model.TimeRange{Start: noon, End: instant("01T18:00:00").Time()}
	idx := read(t, directory(t, "B"), am, pm)
	q := request(am)
	q.Times.End, q.Security = pm.Times.End, "A"
	out, err := guanchao.Query(t.Context(), client(t, idx), news.StockEndpoint(), selection, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrCodeNotFound) || len(out.Records) != 3 {
		t.Fatal("另一只证券的新闻仍可交付", out, err)
	}
	for _, rec := range out.Records {
		if ids := rec.Value.Securities; len(ids) != 2 || ids[0] != "A" || ids[1] != "" {
			t.Fatal("丢失或错配证券", rec.Value.Securities)
		}
	}
	if len(out.Failures) != 2 {
		t.Fatalf("上午、下午各应有一个缺口，得到 %d 个", len(out.Failures))
	}
	for _, want := range []model.TimeRange{am.Times, pm.Times} {
		found := false
		for _, f := range out.Failures {
			if span := f.Coverage.Times; span != nil && span.Start.Equal(want.Start) && span.End.Equal(want.End) && errors.Is(f.Err, model.ErrCodeNotFound) {
				found = true
			}
		}
		if !found {
			t.Fatal("缺少证券映射失败时段", want)
		}
	}
}
