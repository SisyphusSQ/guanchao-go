package moneytree_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// 三个场所使用同一合成代码。退市股票沿用更早的观察日，上市股票可有未来摘牌日。
const (
	listPath    = "/stocks/stocks_list.csv"
	listHeader  = "code,symbol,name,exchange,exchange_code,curr_type,list_status,list_date,delist_date,observed_date,market\n"
	shProfile   = "000008,000008.SH,示例沪,SH,SSE,CNY,L,20000101,20270101,20261230,主板\n"
	szProfile   = "000008,000008.SZ,示例深,SZ,SZSE,CNY,D,20020101,20151201,20260524,主板\n"
	bjProfile   = "000008,000008.BJ,示例北,BJ,BSE,CNY,P,20240101,,20261230,北交所\n"
	allProfiles = shProfile + szProfile + bjProfile
)

func TestStockDirectory(t *testing.T) {
	r := providertest.NewRecorder(time.Now(), issue(listPath), reply("text/csv", listHeader+allProfiles))
	c, err := moneytree.NewDirectoryClient(security.StockListConfig{Transport: r}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	ep := security.StockListEndpoint()
	var req security.StockListRequest
	denied := selection
	denied.Use = ""
	if _, err := guanchao.Query(t.Context(), c, ep, denied, req); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("missing use: %v", err)
	}
	if err := guanchao.Check(c, ep, selection, security.StockListRequest{Expected: map[model.Venue]int{model.VenueXSHE: 1}}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("incomplete counts: %v", err)
	}
	if err := guanchao.Check(c, security.StockDetailEndpoint(), selection, sz); !errors.Is(err, model.ErrUnsupported) || len(r.Calls()) != 0 {
		t.Fatal("preflight sent traffic or advertised an independent detail endpoint")
	}
	out, err := guanchao.Query(t.Context(), c, ep, selection, req)
	if !errors.Is(err, security.ErrUnverifiedStockCount) || !errors.Is(err, model.ErrPartial) || errors.Is(err, guanchao.ErrTruncated) || len(out.Records) != 3 || out.Meta.Collected == nil {
		t.Fatalf("records=%d err=%v", len(out.Records), err)
	}
	szRow, err := security.FindStock(out, sz)
	if err != nil || szRow.Meta.Source != moneytree.Source || szRow.Value.Listing != security.Delisted || szRow.Value.ObservedOn != "2026-05-24" || szRow.Value.Symbol != "000008.SZ" {
		t.Fatalf("SZ: %v", err)
	}
	id := sz
	id.Venue = model.VenueXSHG
	shRow, err := security.FindStock(out, id)
	if err != nil || shRow.Value.Listing != security.Listed || shRow.Value.DelistedOn != "2027-01-01" || shRow.Value.Currency != model.CurrencyCNY || shRow.Value.Name != "示例沪" {
		t.Fatalf("SH: %v", err)
	}
	id.Venue = model.VenueBJSE
	bjRow, err := security.FindStock(out, id)
	if err != nil || bjRow.Value.Listing != security.ListingSuspended || bjRow.Value.ObservedOn != "2026-12-30" || len(r.Calls()) != 2 {
		t.Fatalf("BJ: %v calls=%d", err, len(r.Calls()))
	}
	id.Code = "000007"
	if _, err := security.FindStock(out, id); !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, security.ErrUnverifiedStockCount) {
		t.Fatalf("missing code: %v", err)
	}
	if _, err := json.Marshal(out); err != nil {
		t.Fatal(err)
	}
}

func TestStockDirectoryCoverage(t *testing.T) {
	q := security.StockListRequest{Expected: map[model.Venue]int{model.VenueXSHG: 1, model.VenueXSHE: 1, model.VenueBJSE: 1}}
	for _, tc := range []struct {
		name, body string
		want       error
		n          int
	}{
		{"complete", allProfiles, nil, 3},
		{"missing venue", shProfile + szProfile, guanchao.ErrTruncated, 2},
		{"duplicate", allProfiles + strings.Replace(shProfile, "示例沪", "另一名称", 1), guanchao.ErrKeyConflict, 2},
		{"venue mismatch", strings.Replace(allProfiles, ",SSE,", ",BSE,", 1), model.ErrData, 2},
		{"unknown listing", strings.Replace(allProfiles, ",D,", ",Z,", 1), model.ErrData, 2},
		{"invalid date", strings.Replace(allProfiles, "20260524", "20260230", 1), model.ErrData, 2},
		{"bad currency", strings.Replace(allProfiles, "CNY", "", 1), model.ErrData, 2},
		{"cut row", allProfiles + "000009,000009.SZ", model.ErrParse, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := providertest.NewRecorder(time.Now(), issue(listPath), reply("text/csv", listHeader+tc.body))
			c, err := moneytree.NewDirectoryClient(security.StockListConfig{Transport: r})
			if err != nil {
				t.Fatal(err)
			}
			out, err := guanchao.Query(t.Context(), c, security.StockListEndpoint(), selection, q)
			if !errors.Is(err, tc.want) || len(out.Records) != tc.n || (tc.want == nil) != (out.Completeness == model.Complete) {
				t.Fatalf("records=%d state=%v err=%v", len(out.Records), out.Completeness, err)
			}
			if tc.name == "duplicate" {
				id := sz
				id.Venue = model.VenueXSHG
				if _, err := security.FindStock(out, id); !errors.Is(err, guanchao.ErrKeyConflict) {
					t.Fatalf("returned a conflicting row: %v", err)
				}
			}
		})
	}
}

func TestStockDirectorySourceLimits(t *testing.T) {
	r := providertest.NewRecorder(time.Now(), providertest.Reply{Status: http.StatusForbidden})
	cfg := security.StockListConfig{Transport: r, Policy: guanchao.HTTPPolicy{MaxAttempts: 2}}
	if _, err := moneytree.NewDirectoryClient(cfg); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("accepted retry")
	}
	cfg.Policy.MaxAttempts = 1
	c, err := moneytree.NewDirectoryClient(cfg, guanchao.WithEnvironment(guanchao.Offline))
	if err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(c, security.StockListEndpoint(), selection, security.StockListRequest{}); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("offline admitted")
	}
	c, err = moneytree.NewDirectoryClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(t.Context(), c, security.StockListEndpoint(), selection, security.StockListRequest{}); !errors.Is(err, model.ErrUnauthorized) || len(r.Calls()) != 1 {
		t.Fatalf("authorization: %v", err)
	}
	catalog, err := admission.Builtin().Disable(admission.Path{Source: moneytree.Source, Market: model.MarketCN, Asset: model.AssetStock, Mode: admission.Online, Capability: "security.stock_list", Granularity: "snapshot"}, "test", "目录停用")
	if err != nil {
		t.Fatal(err)
	}
	c, err = moneytree.NewDirectoryClient(cfg, guanchao.WithCatalog(catalog))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(t.Context(), c, security.StockListEndpoint(), selection, security.StockListRequest{}); !errors.Is(err, admission.ErrSuspended) || len(r.Calls()) != 1 {
		t.Fatalf("suspension: %v", err)
	}
}
