package research_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/research"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

var (
	market    = research.Catalog{Market: "CN", Kind: research.Stock, Source: "desk"}
	days      = model.DateRange{Start: "2025-06-01", End: "2025-06-03"}
	cutoff    = time.Date(2025, 6, 4, 0, 0, 0, 0, time.UTC)
	steel     = research.IndustryID{Key: sector.Key{System: "own", Market: "CN", Kind: sector.Industry, Version: "2025"}, Code: "01"}
	stock     = model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000A"}
	other     = model.InstrumentID{Market: "HK", Venue: "XHKG", Asset: "stock", Code: "000A"}
	firm      = research.Party{ID: "I", Name: "研究所甲"}
	team      = []research.Party{{ID: "1", Name: "研究员甲"}, {ID: "2", Name: "研究员乙"}}
	query     = research.Query{Catalog: market, Dates: days, AsOf: cutoff}
	selection = guanchao.Selection{Source: "own", Method: model.MethodFile}
)

func report(id string) research.Report {
	return research.Report{
		Day: days.Start, Type: "专题", Title: "同标题", Institution: firm, Analysts: team, Stocks: []model.InstrumentID{stock},
		Origin: content.Origin{ID: content.ID{Namespace: market.Source, Value: id, Version: "1"}, Publisher: "示例来源",
			URL: "https://example.invalid/" + id, Published: model.Publication{Day: days.Start, Zone: "Asia/Shanghai"}},
	}
}

func archive(rows ...research.Report) research.Archive {
	return research.Archive{Catalog: market, Dates: days, Through: cutoff, Status: research.Complete, Rows: rows}
}

func read(t *testing.T, a ...research.Archive) (*research.Index, error) {
	t.Helper()
	var scopes []security.Scope
	var snapshots []security.Snapshot
	for _, s := range []model.InstrumentID{stock, other} {
		scope := security.Scope{Market: s.Market, Venue: s.Venue, Asset: s.Asset}
		scopes = append(scopes, scope)
		snapshots = append(snapshots, security.Snapshot{Scope: scope, Dates: days, Complete: true, Published: model.Publication{Day: "2025-05-29", Zone: "Asia/Shanghai"}, Entries: []security.Entry{{ID: security.ID(s.Market), Instrument: s}}})
	}
	d, err := security.NewDirectory("demo-dir", snapshots, scopes...)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	return research.Read("own", bytes.NewReader(raw), d)
}

func open(t *testing.T, a ...research.Archive) *research.Index {
	t.Helper()
	idx, err := read(t, a...)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func client(t *testing.T, idx *research.Index) *guanchao.Client {
	t.Helper()
	c := guanchao.NewClient()
	if err := idx.RegisterSearch(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPaginationAndSubjects(t *testing.T) {
	ctx := context.Background()
	a, b := report("a"), report("b")
	x := archive(a, b, a)
	y, z := archive(a), archive(a)
	y.Catalog.Market = "HK"
	y.Rows[0].Stocks = []model.InstrumentID{other}
	z.Catalog.Kind = research.Industry
	z.Rows[0].Stocks = nil
	z.Rows[0].Industries = []research.IndustryID{steel}
	idx := open(t, x, y, z, archive(a))
	if len(idx.Capabilities()) != 3 {
		t.Fatal(idx.Capabilities())
	}
	c := client(t, idx)
	ep := research.SearchEndpoint()
	q := query
	q.PageSize, q.Analyst, q.Institution, q.Type = 1, team[1], firm, "专题"
	first, err := guanchao.QueryPage(ctx, c, ep, selection, q, "")
	if err != nil || first.Next == "" || *first.Info.Total != 2 || len(first.Result.Records) != 1 {
		t.Fatal(first, err)
	}
	r, err := guanchao.Query(ctx, c, ep, selection, q)
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Key() == r.Records[1].Value.Key() {
		t.Fatal(r, err)
	}
	key := r.Records[0].Value.Key()
	q.Catalog = y.Catalog
	q.Security = "HK"
	if _, err = guanchao.QueryPage(ctx, c, ep, selection, q, first.Next); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
	r, err = guanchao.Query(ctx, c, ep, selection, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Key() == key || r.Records[0].Value.Securities[0] != "HK" {
		t.Fatal(r, err)
	}
	q.Catalog = z.Catalog
	q.Security, q.Industry = "", steel
	r, err = guanchao.Query(ctx, c, ep, selection, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Key() == key || len(r.Records[0].Value.Stocks) > 0 {
		t.Fatal(r, err)
	}
	q.Industry.Key.Version = "2019"
	if r, err = idx.Search(ctx, q); err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
}

func TestHistoryAndUnknownFields(t *testing.T) {
	ctx := context.Background()
	a := report("a")
	b := a
	b.Previous = a.Origin.ID
	b.Day, b.Origin.Published.Day = days.End, days.End
	b.Origin.ID.Version = "2"
	b.Analysts = nil
	b.Institution = research.Party{}
	idx := open(t, archive(b, a))
	q := query
	q.AsOf = time.Date(2025, 6, 2, 15, 0, 0, 0, time.UTC)
	changed := research.Ref{Market: "CN", Kind: research.Stock, ID: b.Origin.ID}
	if _, err := idx.Resolve(ctx, changed, q.AsOf); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	r, err := idx.Search(ctx, q)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	r.Records[0].Value.Analysts[0].Name = "改写"
	again, err := idx.Resolve(ctx, r.Records[0].Value.Ref(), q.AsOf)
	if err != nil || again.Analysts[0] != team[0] {
		t.Fatal(again, err)
	}
	q.AsOf = cutoff
	r, err = idx.Search(ctx, q)
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Previous != a.Origin.ID {
		t.Fatal(r, err)
	}
	q.Analyst = team[0]
	if r, err = idx.Search(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	q.Analyst.Name = team[1].Name
	if r, err = idx.Search(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	q.ID = a.Origin.ID
	if r, err = idx.Search(ctx, q); err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
}

func TestRestrictedAndIncomplete(t *testing.T) {
	ctx := context.Background()
	for _, raw := range []string{`[{"Rows":[{"PDF":"private"}]}]`, `[{"Rows":[{"Title":"private","title":"public"}]}]`} {
		if _, err := research.Read("own", strings.NewReader(raw), nil); !errors.Is(err, model.ErrParse) || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
	a := archive(report("A"), report("A"))
	total := 2
	a.Total = &total
	if r, err := open(t, a).Search(ctx, query); !errors.Is(err, guanchao.ErrTruncated) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	a.Rows[1].Title = "冲突"
	if _, err := read(t, a); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
	a = archive()
	a.Status = research.Denied
	if r, err := open(t, a).Search(ctx, query); !errors.Is(err, model.ErrUnauthorized) || r.Empty() {
		t.Fatal(r, err)
	}
}

func TestCatalogEnvironment(t *testing.T) {
	const use = guanchao.Server | guanchao.Scheduled
	c := guanchao.NewClient(guanchao.WithEnvironment(use))
	denied := archive()
	denied.Status = research.Denied
	index := open(t, denied)
	if err := index.RegisterSearch(c); err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(c, research.SearchEndpoint(), selection, query); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("仅本机", err)
	}
	c = guanchao.NewClient(guanchao.WithEnvironment(use))
	if err := index.RegisterSearchFor(c, use); err != nil {
		t.Fatal(err)
	}
	r, err := guanchao.Query(t.Context(), c, research.SearchEndpoint(), selection, query)
	if !errors.Is(err, model.ErrUnauthorized) || r.Empty() {
		t.Fatal("拒权目录不能变成空集", r, err)
	}
}

func TestResourceKeepsVersion(t *testing.T) {
	before := report("same")
	after := before
	after.Previous = before.Origin.ID
	after.Origin.ID.Version = "2"
	after.Origin.Published.Day = days.End
	after.Day = days.End
	after.Origin.URL = "https://example.invalid/new"
	idx := open(t, archive(before, after))
	q := research.Document{Ref: research.Ref{Market: market.Market, Kind: market.Kind, ID: after.Origin.ID}, Part: "main", Kind: content.PDF, AsOf: cutoff.Add(-24 * time.Hour)}
	if _, err := idx.Resource(t.Context(), q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	q.AsOf = cutoff
	q.Ref.ID = before.Origin.ID
	old, err := idx.Resource(t.Context(), q)
	if err != nil || old.Origin.URL != before.Origin.URL || old.Origin.ID != before.Origin.ID {
		t.Fatal(old, err)
	}
	q.Ref.ID = after.Origin.ID
	current, err := idx.Resource(t.Context(), q)
	if err != nil || current.Origin.URL != after.Origin.URL {
		t.Fatal(err)
	}
	q.Ref.ID.Version = "3"
	if _, err := idx.Resource(t.Context(), q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
}
