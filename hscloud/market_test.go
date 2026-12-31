package hscloud_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/hscloud"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

var market = hscloud.MarketRequest{Dates: directory.Dates, Page: 1, Size: 3, Type: "70"}

func marketConfig(m *transport, rows ...row) hscloud.Config {
	cfg := config(m, rows...)
	cfg.Grants = append(cfg.Grants[:1], hscloud.Grant{Product: hscloud.MarketOriginals})
	permit := cfg.Authorize
	cfg.Authorize = func(ctx context.Context, p hscloud.Product, ref hscloud.Reference, r *content.Resource) error {
		if p == hscloud.MarketOriginals && ref == (hscloud.Reference{}) && r == nil {
			return nil
		}
		return permit(ctx, p, ref, r)
	}
	return cfg
}

func record(code, id string, page int) row {
	return row{"secu_code": code, "tname": reference.Table, "url_id": id, "info_publ_date": "2026-01-02", "info_title": "同日自编", "info_type": "70", "page_no": strconv.Itoa(page), "page_count": "3"}
}

func TestMarketGrant(t *testing.T) {
	m := &transport{status: 200}
	cfg := marketConfig(m, record(stock.Code, reference.URLID, 1))
	cfg.Grants[1].Venue = stock.Venue
	if _, err := hscloud.NewClient(cfg); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	cfg.Grants[1].Venue = ""
	if _, err := gc.Query(t.Context(), client(t, config(m)), hscloud.MarketEndpoint(), sel, market); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	cfg.Grants = cfg.Grants[1:]
	c := client(t, cfg)
	if _, err := gc.Query(t.Context(), c, hscloud.DirectoryEndpoint(), sel, directory); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	bad := directory
	bad.Stock.Code = ""
	if _, err := gc.Query(t.Context(), client(t, marketConfig(m)), hscloud.DirectoryEndpoint(), sel, bad); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	q := market
	q.Size = 201
	if _, err := gc.Query(t.Context(), c, hscloud.MarketEndpoint(), sel, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	denied := cfg
	denied.Authorize = config(m).Authorize
	if _, err := gc.Query(t.Context(), client(t, denied), hscloud.MarketEndpoint(), sel, market); !errors.Is(err, model.ErrUnauthorized) || m.calls != 0 {
		t.Fatal(err, m.calls)
	}

	decode := cfg.Decode
	cfg.Decode = func(ctx context.Context, p hscloud.Product, resp gc.HTTPResponse) ([]row, error) {
		if p != hscloud.MarketOriginals {
			return nil, model.ErrProtocol
		}
		return decode(ctx, p, resp)
	}
	r, err := gc.Query(t.Context(), client(t, cfg), hscloud.MarketEndpoint(), sel, market)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || errors.Is(err, gc.ErrTruncated) ||
		len(r.Records) != 1 || r.Records[0].Value.URLID != reference.URLID || m.calls != 1 ||
		m.path != "/gildataastock/v1/astockinfo/as_stockannori?end_date=2026-01-02&info_type=70&page_count=3&page_no=1&start_date=2026-01-01" {
		t.Fatal(r, err, m)
	}
}

func TestMarketBoundaries(t *testing.T) {
	m := &transport{status: 200}
	full := []row{record("000001", "1", 1), record("", "2", 1), record(stock.Code, "3", 2)}
	r, err := gc.Query(t.Context(), client(t, marketConfig(m, full...)), hscloud.MarketEndpoint(), sel, market)
	if !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrData) || len(r.Records) != 1 || r.Records[0].Value.Code != "000001" {
		t.Fatal(r, err)
	}
	r, err = gc.Query(t.Context(), client(t, marketConfig(m, append(full, record(stock.Code, "4", 1))...)), hscloud.MarketEndpoint(), sel, market)
	if !errors.Is(err, model.ErrProtocol) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	r, err = gc.Query(t.Context(), client(t, marketConfig(m, []row{}...)), hscloud.MarketEndpoint(), sel, market)
	if !errors.Is(err, model.ErrNotCovered) || r.Empty() || m.calls != 3 {
		t.Fatal(r, err, m.calls)
	}
}

func identity(t *testing.T, ambiguous bool) *security.Directory {
	t.Helper()
	sh := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock}
	sz := sh
	sz.Venue = model.VenueXSHE
	one := security.Snapshot{Scope: sh, Dates: directory.Dates, Complete: true, Published: model.Publication{Day: "2025-12-30", Zone: "Asia/Shanghai"},
		Entries: []security.Entry{{ID: "history", Instrument: stock, Codes: map[string]string{hscloud.Source: stock.Code}}}}
	other := one
	other.Scope = sz
	other.Entries = nil
	if ambiguous {
		code := stock
		code.Venue, code.Code = sz.Venue, "000001"
		other.Entries = []security.Entry{{ID: "other", Instrument: code, Codes: map[string]string{hscloud.Source: stock.Code}}}
	}
	d, err := security.NewDirectory("own", []security.Snapshot{one, other}, sh, sz)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCompareDirectories(t *testing.T) {
	m := &transport{status: 200}
	all := func(page int, items ...row) hscloud.MarketPage {
		q := market
		q.Page = page
		r, err := gc.Query(t.Context(), client(t, marketConfig(m, items...)), hscloud.MarketEndpoint(), sel, q)
		if !errors.Is(err, model.ErrNotCovered) {
			t.Fatal(err)
		}
		return hscloud.MarketPage{Query: q, Result: r}
	}
	single := func(page int, items ...row) hscloud.StockPage {
		q := directory
		q.Page = page
		r, err := gc.Query(t.Context(), client(t, marketConfig(m, items...)), hscloud.DirectoryEndpoint(), sel, q)
		if !errors.Is(err, model.ErrNotCovered) {
			t.Fatal(err)
		}
		return hscloud.StockPage{Query: q, Result: r}
	}
	a := record(stock.Code, reference.URLID, 1)
	a["secu_abbr"] = "原简称"
	b := record(stock.Code, "00002", 1)
	c := record("000001", reference.URLID, 1)
	both := []hscloud.MarketPage{all(1, a, b, c)}
	a["secu_abbr"] = "新简称"
	stocks := []hscloud.StockPage{single(1, b, a)}
	d := identity(t, false)
	asOf := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	match := func() (model.Result[hscloud.DirectoryMatch], error) {
		return hscloud.CompareDirectories(t.Context(), d, asOf, both, stocks)
	}
	r, err := match()
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, gc.ErrTruncated) || len(r.Records) != 2 ||
		r.Records[0].Value.Security != "history" || r.Records[0].Value.Market.Name != "原简称" || r.Records[0].Value.Stock.Name != "新简称" ||
		r.Records[1].Value.Stock.URLID != "00002" || r.Records[0].Value.Stock.Row != 2 {
		t.Fatal(r, err)
	}
	asOf = asOf.AddDate(0, 0, -6)
	if r, err := match(); len(r.Records) != 0 || !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(r, err)
	}
	asOf = asOf.AddDate(0, 0, 6)
	scope := security.Scope{Market: stock.Market, Venue: stock.Venue, Asset: stock.Asset}
	one, err := security.NewDirectory("onlysh", []security.Snapshot{{Scope: scope, Dates: directory.Dates, Complete: true,
		Published: model.Publication{Day: "2025-12-30", Zone: "Asia/Shanghai"}, Entries: []security.Entry{{ID: "history", Instrument: stock, Codes: map[string]string{hscloud.Source: stock.Code}}}}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := hscloud.CompareDirectories(t.Context(), one, asOf, both, stocks); len(r.Records) != 0 || !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("缺另一地身份范围", r, err)
	}
	amb := identity(t, true)
	if r, err := hscloud.CompareDirectories(t.Context(), amb, asOf, both, stocks); len(r.Records) != 0 || !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatal(r, err)
	}
	both = append(both, all(3, record(stock.Code, reference.URLID, 3), record(stock.Code, "unrelated", 3), record(stock.Code, "101", 3)))
	stocks = append(stocks, single(2, record(stock.Code, "102", 2)))
	r, err = match()
	if len(r.Records) != 1 || r.Records[0].Value.Stock.URLID != "00002" || !errors.Is(err, gc.ErrKeyConflict) {
		t.Fatal(r, err)
	}
	var gaps, unpaired int
	for _, f := range r.Failures {
		if strings.HasSuffix(f.Object, ".gap") {
			gaps++
		}
		if strings.HasSuffix(f.Object, ".unpaired") {
			unpaired++
		}
	}
	if gaps != 1 || unpaired != 2 {
		t.Fatal(r.Failures)
	}
	stocks[1].Query.Type = ""
	if _, err := match(); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	stocks = stocks[:1]
	both[0].Result.Meta.Source = "other"
	if _, err := match(); !errors.Is(err, model.ErrInvalidResult) {
		t.Fatal(err)
	}
}
