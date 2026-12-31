package disclosure_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/disclosure"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

var (
	dates     = model.DateRange{Start: "2025-06-01", End: "2025-06-03"}
	stock     = model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetStock, Code: "0000AA"}
	asOf      = time.Date(2025, 6, 4, 0, 0, 0, 0, time.UTC)
	query     = disclosure.Query{Dates: dates, Venue: stock.Venue, AsOf: asOf, Security: "stock-A", PageSize: 1}
	selection = guanchao.Selection{Source: "own", Method: model.MethodFile}
)

func read(t *testing.T, archives ...disclosure.Archive) (*disclosure.Index, error) {
	t.Helper()
	scope := security.Scope{Market: stock.Market, Venue: stock.Venue, Asset: stock.Asset}
	d, err := security.NewDirectory("demo", []security.Snapshot{{
		Scope: scope, Dates: dates, Published: model.Publication{Day: "2025-05-31", Zone: "Asia/Shanghai"}, Complete: true,
		Entries: []security.Entry{{ID: "stock-A", Instrument: stock}},
	}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(archives)
	if err != nil {
		t.Fatal(err)
	}
	return disclosure.Read("own", bytes.NewReader(raw), d)
}

func open(t *testing.T, archives ...disclosure.Archive) *disclosure.Index {
	t.Helper()
	idx, err := read(t, archives...)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func entry(s, n string) disclosure.Record {
	instant, _ := model.ParseInstant("2025-06-01T18:00:00+08:00")
	return disclosure.Record{Instrument: stock, Issuer: "issuerA", Day: dates.Start, Title: "同标题", Category: "其他", Event: disclosure.Original,
		Origin: content.Origin{ID: content.ID{Namespace: s, Value: n, Version: "1"}, Publisher: "示例" + s, URL: "https://example.invalid/" + s + "/" + n, Published: model.Publication{At: &instant}}}
}

func archive(s string, rows ...disclosure.Record) disclosure.Archive {
	return disclosure.Archive{Kind: disclosure.Notice, Source: s, Venue: stock.Venue, Dates: dates, Rows: rows, Through: asOf, Complete: true}
}

func client(t *testing.T, idx *disclosure.Index, options ...guanchao.Option) *guanchao.Client {
	t.Helper()
	c := guanchao.NewClient(options...)
	if err := idx.RegisterNotices(c); err != nil {
		t.Fatal(err)
	}
	if err := idx.RegisterHints(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestChannelsAndVisibility(t *testing.T) {
	ctx := context.Background()
	a, b := entry("one", "A"), entry("two", "99")
	a.Canonical = content.ID{Namespace: "issuerA", Value: "2025-001", Version: "1"}
	b.Canonical = a.Canonical
	b.Title = "渠道二简称"
	b.Origin.Published = model.Publication{Day: "2025-06-02", Zone: "Asia/Shanghai"}
	idx := open(t, archive("two", b, entry("two", "B")), archive("one", a, entry("one", "B"), a))
	q := query
	q.AsOf = time.Date(2025, 6, 1, 10, 0, 0, 0, time.UTC)
	res, err := idx.Notices(ctx, q)
	if err != nil || len(res.Records) != 3 {
		t.Fatal(res, err)
	}
	for _, row := range res.Records {
		if len(row.Value.Sources) != 1 {
			t.Fatal("带出另一渠道的未来版本")
		}
		*row.Value.Sources[0].Origin.Published.At = model.Instant{}
	}
	q.Reference = a.Canonical
	q.AsOf = time.Date(2025, 6, 2, 15, 59, 59, 0, time.UTC)
	res, err = idx.Notices(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(res.Records) != 1 || len(res.Records[0].Value.Sources) != 1 {
		t.Fatal(res, err)
	}
	q.AsOf = q.AsOf.Add(time.Second)
	res, err = idx.Notices(ctx, q)
	if err != nil || len(res.Records) != 1 || !res.Records[0].Value.Trusted {
		t.Fatal(res, err)
	}
	rows := res.Records[0].Value.Sources
	if len(rows) != 2 || rows[0].Origin.URL != a.Origin.URL || rows[1].Title != b.Title || rows[1].Origin.URL != b.Origin.URL {
		t.Fatal(rows)
	}
	q.Source = "two"
	q.Version = "1"
	q.Category = "其他"
	res, err = idx.Notices(ctx, q)
	if err != nil || len(res.Records) != 1 || len(res.Records[0].Value.Sources) != 1 || res.Records[0].Value.Sources[0].Origin.ID != b.Origin.ID {
		t.Fatal(res, err)
	}
	q.Version = "unknown"
	if res, err = idx.Notices(ctx, q); err != nil || !res.Empty() {
		t.Fatal(res, err)
	}
}

func revisions() disclosure.Archive {
	first := entry("one", "1")
	records := []disclosure.Record{first}
	for i, e := range []disclosure.Event{disclosure.Supplement, disclosure.Correction, disclosure.Update, disclosure.Withdrawal} {
		r := first
		r.Event = e
		r.Parent = first.Origin.ID
		r.Origin.ID.Version = string(e)
		if i == 3 {
			r.Day = dates.End
			r.Origin.Published = model.Publication{Day: r.Day, Zone: "Asia/Shanghai"}
		}
		records = append(records, r)
	}
	return archive("one", append(records, first)...)
}

func TestRevisionsAndPaging(t *testing.T) {
	ctx := context.Background()
	idx := open(t, revisions())
	c := client(t, idx)
	ep := disclosure.NoticeEndpoint()
	res, err := guanchao.Query(ctx, c, ep, selection, query)
	if err != nil || len(res.Records) != 5 || res.Records[0].Value.Event != disclosure.Withdrawal {
		t.Fatal(res, err)
	}
	first := entry("one", "1")
	for _, r := range res.Records {
		if r.Value.Event != disclosure.Original && r.Value.Parent != first.Origin.ID {
			t.Fatal(r)
		}
	}
	q := query
	q.AsOf = time.Date(2025, 6, 2, 0, 0, 0, 0, time.UTC)
	res, err = idx.Notices(ctx, q)
	if err != nil || len(res.Records) != 4 {
		t.Fatal(res, err)
	}
	page, err := guanchao.QueryPage(ctx, c, ep, selection, query, "")
	if err != nil || page.Next == "" || len(page.Result.Records) != 1 || *page.Info.Total != 5 {
		t.Fatal(page, err)
	}
	if _, err = guanchao.QueryPage(ctx, c, ep, selection, q, page.Next); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
	q.Event = disclosure.Correction
	res, err = idx.Notices(ctx, q)
	if err != nil || len(res.Records) != 1 || res.Records[0].Value.Event != q.Event {
		t.Fatal(res, err)
	}
	related := query
	related.Parent = first.Origin.ID
	if res, err = idx.Notices(ctx, related); err != nil || len(res.Records) != 4 || res.Records[0].Value.Event != disclosure.Withdrawal {
		t.Fatal(res, err)
	}
	limited := client(t, idx, guanchao.WithPageLimit(2))
	if res, err = guanchao.Query(ctx, limited, ep, selection, query); !errors.Is(err, guanchao.ErrPageLimit) || len(res.Records) != 2 {
		t.Fatal(res, err)
	}
}

func TestStreamResume(t *testing.T) {
	ctx := context.Background()
	idx := open(t, revisions())
	c := client(t, idx)
	plan := guanchao.Pagination[disclosure.Query, disclosure.Item]{Key: disclosure.Item.Key}
	var keys []string
	stop := errors.New("模拟中断")
	consume := func(page model.Result[disclosure.Item], _ guanchao.Checkpoint) error {
		keys = append(keys, page.Records[0].Value.Key())
		return nil
	}
	first, err := guanchao.Stream(ctx, c, disclosure.NoticeEndpoint(), selection, query, plan, guanchao.Checkpoint{}, func(page model.Result[disclosure.Item], cp guanchao.Checkpoint) error {
		if len(keys) == 2 {
			return stop
		}
		return consume(page, cp)
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if _, err = guanchao.Stream(ctx, c, disclosure.NoticeEndpoint(), selection, query, plan, first.Checkpoint, consume); err != nil {
		t.Fatal(err)
	}
	r, err := idx.Notices(ctx, query)
	if err != nil || len(keys) != len(r.Records) {
		t.Fatal(keys, r, err)
	}
	for i, k := range keys {
		if r.Records[i].Value.Key() != k {
			t.Fatal(keys)
		}
	}
}

func TestMarketGapsAndTruncation(t *testing.T) {
	a := revisions()
	total := 6
	a.Total = &total
	unknown := entry("two", "unknown")
	unknown.Origin.Published = model.Publication{}
	b := archive("two", unknown)
	c := client(t, open(t, a, b))
	q := query
	q.Venue = ""
	r, err := guanchao.Query(context.Background(), c, disclosure.NoticeEndpoint(), selection, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 5 {
		t.Fatal(r, err)
	}
	var missing []string
	for _, f := range r.Failures {
		missing = append(missing, f.Object)
	}
	if !slices.Contains(missing, "XSHG") || !slices.Contains(missing, "BJSE") {
		t.Fatal(missing)
	}
	a = archive("one", []disclosure.Record{}...)
	b = a
	a.Dates.End = dates.Start
	b.Dates.Start = dates.End
	r, err = open(t, b, a).Notices(context.Background(), query)
	if !errors.Is(err, model.ErrNotCovered) || r.Empty() || len(r.Failures) != 1 || *r.Failures[0].Coverage.Dates != (model.DateRange{Start: "2025-06-02", End: "2025-06-02"}) {
		t.Fatal(r, err)
	}
}

func TestHintAndCoverage(t *testing.T) {
	row := entry("publisher", "ID")
	row.Category = "资料变更"
	row.Event = disclosure.Update
	a := archive("publisher", row)
	a.Kind = disclosure.Hint
	idx := open(t, a)
	ctx := context.Background()
	out, err := guanchao.Query(ctx, client(t, idx), disclosure.HintEndpoint(), selection, query)
	if !errors.Is(err, disclosure.ErrUnlinked) || len(out.Records) != 1 {
		t.Fatal(out, err)
	}
	hint := out.Records[0].Value.Sources[0]
	if hint.Category != row.Category || hint.Origin.Publisher != row.Origin.Publisher {
		t.Fatal(hint)
	}
	if r, err := idx.Notices(ctx, query); !errors.Is(err, model.ErrNotCovered) || r.Empty() || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	a.Rows[0].Parent = content.ID{Namespace: "publisher", Value: "prior", Version: "1"}
	q := query
	q.AsOf = q.AsOf.Add(time.Hour)
	if r, err := open(t, a).Hints(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	a.Rows[0].Instrument.Code = "other"
	if r, err := open(t, a).Hints(ctx, query); !errors.Is(err, model.ErrCodeNotFound) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}

func TestConflictAndRestrictedFields(t *testing.T) {
	a := entry("one", "a")
	b := a
	b.Title = "同编号不同内容"
	if _, err := read(t, archive("one", a, b)); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
	d, err := security.NewDirectory("demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`[{"Body":"private"}]`, `[{"Rows":[{"Origin":{"URL":"private","url":"other"}}]}]`, `[] []`} {
		if _, err := disclosure.Read("demo", strings.NewReader(bad), d); !errors.Is(err, model.ErrParse) || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
}

func TestVenueScopedDirectory(t *testing.T) {
	var archives []disclosure.Archive
	var snapshots []security.Snapshot
	for _, venue := range []model.Venue{"XSHG", "XSHE", "BJSE"} {
		row := entry("one", "shared")
		row.Instrument.Venue = venue
		if venue == "BJSE" {
			row.Origin.Published = model.Publication{}
		}
		a := archive("one", row)
		a.Venue = venue
		archives = append(archives, a)
		snapshots = append(snapshots, security.Snapshot{
			Scope: security.Scope{Market: "CN", Venue: venue, Asset: model.AssetStock}, Dates: dates,
			Published: model.Publication{Day: "2025-05-30", Zone: "Asia/Shanghai"}, Complete: true,
			Entries: []security.Entry{{ID: security.ID(venue), Instrument: row.Instrument}},
		})
	}
	d, err := security.NewDirectory("directory", snapshots)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(archives)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := disclosure.Read("own", bytes.NewReader(raw), d)
	if err != nil {
		t.Fatal(err)
	}
	q := query
	q.Venue, q.Security = "", ""
	r, err := idx.Notices(context.Background(), q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 2 || r.Records[0].Value.Security == r.Records[1].Value.Security || len(r.Failures) != 1 || r.Failures[0].Object != "BJSE" {
		t.Fatal(r, err)
	}
	q.Security = "XSHG"
	r, err = idx.Notices(context.Background(), q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Security != q.Security {
		t.Fatal(r, err)
	}
}
