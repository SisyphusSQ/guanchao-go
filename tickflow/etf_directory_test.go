package tickflow_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func etfEntry(code, exchange string) string {
	return strings.Replace(instrument(code, exchange), `"type":"stock"`, `"type":"etf"`, 1)
}

func TestETFDirectory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		other := strings.Replace(etfEntry("159915", "SZ"), `,"listing_date":"2024-01-02"`, "", 1)
		rec := providertest.NewRecorder(time.Now(), market("SH", 1, etfEntry("510300", "SH")),
			reply(`{"data":[`+other+`]}`), reply(`{"data":[]}`))
		paths := []string{"/v1/exchanges/SH/instruments?type=etf", "/v1/instruments?symbols=159915.SZ", "/v1/instruments?symbols=161725.SZ"}
		tr := transport(func(req *http.Request) (*http.Response, error) {
			n := len(rec.Calls())
			if n >= len(paths) || req.Method != "GET" || req.URL.String() != "https://free-api.tickflow.org"+paths[n] || req.Header.Get("x-api-key") != "" {
				t.Fatal("匿名目录请求不符")
			}
			return rec.RoundTrip(req)
		})
		c, err := tickflow.NewETFDirectoryClient(tickflow.ETFDirectoryConfig{Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		ep := etf.ReportedListingEndpoint()
		list := etf.ListingRequest{Venue: model.VenueXSHG}
		blank := selected
		blank.Use = ""
		if _, err := gc.Query(t.Context(), c, ep, blank, list); err == nil {
			t.Fatal("未经用途确认")
		}
		for _, q := range []etf.ListingRequest{{}, {Venue: model.VenueBJSE}, {Venue: model.VenueXSHE, Code: "159915.SZ"}} {
			if _, err := gc.Query(t.Context(), c, ep, selected, q); err == nil || len(rec.Calls()) != 0 {
				t.Fatal(q, err)
			}
		}
		a, err := gc.Query(t.Context(), c, ep, selected, list)
		want := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetETF, Code: "510300"}
		if err != nil || len(a.Records) != 1 || a.Records[0].Value.ID != want || a.Records[0].Value.ReportedListingDate != "2024-01-02" ||
			a.Meta.Collected == nil || a.Meta.Precision != model.PrecisionUnknown {
			t.Fatal(a, err)
		}
		b, err := gc.Query(t.Context(), c, ep, selected, etf.ListingRequest{Venue: model.VenueXSHE, Code: "159915"})
		if err != nil || len(b.Records) != 1 || b.Records[0].Value.Symbol != "159915.SZ" || b.Records[0].Value.ReportedListingDate != "" {
			t.Fatal(b, err)
		}
		if _, err := json.Marshal(b); err != nil {
			t.Fatal(err)
		}
		missing, err := gc.Query(t.Context(), c, ep, selected, etf.ListingRequest{Venue: model.VenueXSHE, Code: "161725"})
		if !errors.Is(err, model.ErrNotCovered) || missing.Completeness != model.NotCovered || len(rec.Calls()) != 3 {
			t.Fatal(missing, err)
		}
	})
}

func TestETFDirectoryBoundaries(t *testing.T) {
	a := etfEntry("510300", "SH")
	f := strings.Replace(a, `"type":"etf"`, `"type":"fund"`, 1)
	for _, tc := range []struct {
		name, code string
		resp       providertest.Reply
		want       error
		valid      int
	}{
		{"different type", "", market("SH", 2, a, instrument("600000", "SH")), model.ErrProtocol, 1},
		{"non ETF", "510300", reply(`{"data":[` + f + `]}`), model.ErrProtocol, 0},
		{"different code", "510500", reply(`{"data":[` + a + `]}`), model.ErrProtocol, 0},
		{"different venue", "", market("SH", 2, a, etfEntry("159915", "SZ")), model.ErrProtocol, 1},
		{"duplicate", "", market("SH", 3, a, a, etfEntry("510500", "SH")), gc.ErrKeyConflict, 1},
		{"short", "", market("SH", 2, a), gc.ErrTruncated, 1},
		{"denied", "", providertest.Reply{Status: http.StatusForbidden}, model.ErrUnauthorized, 0},
		{"limited", "", providertest.Reply{Status: http.StatusTooManyRequests}, model.ErrRateLimited, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := providertest.NewRecorder(time.Now(), tc.resp)
			c, err := tickflow.NewETFDirectoryClient(tickflow.ETFDirectoryConfig{Transport: r})
			if err != nil {
				t.Fatal(err)
			}
			out, err := gc.Query(t.Context(), c, etf.ReportedListingEndpoint(), selected, etf.ListingRequest{Venue: model.VenueXSHG, Code: tc.code})
			if !errors.Is(err, tc.want) || len(out.Records) != tc.valid || len(out.Failures) != 1 || len(r.Calls()) != 1 {
				t.Fatal(out, err)
			}
		})
	}
}
