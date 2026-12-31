package tickflow_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func indexEntry(code, market string) string {
	return strings.Replace(instrument(code, market), `"type":"stock"`, `"type":"index"`, 1)
}

func TestIndexListDetail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		item := indexEntry("000300", "SH")
		other := indexEntry("399300", "SZ")
		r := providertest.NewRecorder(time.Now(), market("SH", 1, item), reply(`{"data":[`+other+`]}`), reply(`{"data":[]}`))
		c, err := tickflow.NewIndexClient(tickflow.IndexConfig{Transport: r}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetIndex, Code: "399300"}
		blank := selected
		blank.Use = ""
		if _, err := guanchao.Query(t.Context(), c, index.DetailEndpoint(), blank, id); err == nil {
			t.Fatal("未经用途确认")
		}
		if _, err := guanchao.Query(t.Context(), c, index.DetailEndpoint(), selected, sz); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
		if _, err := guanchao.Query(t.Context(), c, index.ListEndpoint(), selected, model.Venue("")); !errors.Is(err, model.ErrInvalidRequest) || len(r.Calls()) != 0 {
			t.Fatal(err)
		}
		a, err := guanchao.Query(t.Context(), c, index.ListEndpoint(), selected, model.VenueXSHG)
		if err != nil || len(a.Records) != 1 || a.Records[0].Value.ID.Asset != model.AssetIndex || a.Records[0].Value.Symbol != "000300.SH" || a.Meta.Collected == nil || a.Meta.Precision != model.PrecisionUnknown {
			t.Fatal(err, a)
		}
		b, err := guanchao.Query(t.Context(), c, index.DetailEndpoint(), selected, id)
		if err != nil || len(b.Records) != 1 || b.Records[0].Value.ID != id || b.Records[0].Value.ReportedListingDate != "2024-01-02" || b.Meta.Collected.Time().Sub(a.Meta.Collected.Time()) < time.Second {
			t.Fatal(err, b)
		}
		if _, err := json.Marshal(b); err != nil {
			t.Fatal(err)
		}
		missing, err := guanchao.Query(t.Context(), c, index.DetailEndpoint(), selected, id)
		if !errors.Is(err, model.ErrNotCovered) || missing.Completeness != model.NotCovered || len(r.Calls()) != 3 {
			t.Fatal(missing, err)
		}
	})
}

func TestIndexListFailures(t *testing.T) {
	a, b := indexEntry("399300", "SZ"), indexEntry("399001", "SZ")
	for _, tc := range []struct {
		name     string
		response providertest.Reply
		want     error
		valid    int
	}{
		{"absent name", market("SZ", 2, a, strings.Replace(b, "示例", "", 1)), model.ErrData, 1},
		{"wrong asset", market("SZ", 2, a, instrument("000001", "SZ")), model.ErrProtocol, 1},
		{"duplicate", market("SZ", 3, a, b, b), guanchao.ErrKeyConflict, 1},
		{"short", market("SZ", 2, a), guanchao.ErrTruncated, 1},
		{"venue", market("BJ", 1, a), model.ErrProtocol, 0},
		{"denied", providertest.Reply{Status: http.StatusForbidden}, model.ErrUnauthorized, 0},
		{"limited", providertest.Reply{Status: http.StatusTooManyRequests}, model.ErrRateLimited, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := providertest.NewRecorder(time.Now(), tc.response)
			c, err := tickflow.NewIndexClient(tickflow.IndexConfig{Transport: r})
			if err != nil {
				t.Fatal(err)
			}
			out, err := guanchao.Query(t.Context(), c, index.ListEndpoint(), selected, model.VenueXSHE)
			if !errors.Is(err, tc.want) || len(out.Records) != tc.valid || len(r.Calls()) != 1 || len(out.Failures) != 1 {
				t.Fatal(err, out)
			}
			if tc.name == "absent name" && (out.Failures[0].Object != "name" || out.Failures[0].Instrument == nil || out.Failures[0].Instrument.Code != "399001") {
				t.Fatal(out.Failures)
			}
		})
	}
}
