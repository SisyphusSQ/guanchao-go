package quantsonar_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestETFNAV(t *testing.T) {
	const body = `[
	{"symbol":"159915.SZ","nav_date":"20250415","ann_date":"20250416","unit_nav":1.0001,"accum_nav":1.2,"adj_nav":2,"accum_div":0,"net_asset":3e6,"total_netasset":5e6,"update_flag":1},
	{"symbol":"159915.SZ","nav_date":"20250416","ann_date":"20250417","unit_nav":1,"accum_nav":null},
	{"symbol":"159915.SZ","nav_date":"20250417","unit_nav":1.1,"accum_nav":1.1},
	{"symbol":"159915.SH","nav_date":"20250418","unit_nav":1.5},
	{"symbol":"159915.SZ","nav_date":"20250418","ann_date":"20250417","unit_nav":1.5}
	]`
	c, n, q := navClient(t, body)
	bad := q
	bad.ID.Venue = "XSHG"
	if _, err := gc.Query(t.Context(), c, qs.ETFNAVEndpoint(), selection, bad); !errors.Is(err, model.ErrUnsupported) || *n != 0 {
		t.Fatal(err, *n)
	}
	r, err := gc.Query(t.Context(), c, qs.ETFNAVEndpoint(), selection, q)
	if *n != 1 || len(r.Records) != 3 || !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, fund.MissingNAV) {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Announced != "2025-04-16" || v.Unit.String() != "1.0001" || v.Cumulative.String() != "1.2" || v.Adjusted.String() != "2" || v.AccumulatedDividend.Sign() != 0 || v.UpdateFlag != "1" || v.TotalNetAsset.String() != "5000000" || v.NetAsset.String() != "3000000" {
		t.Fatal(v)
	}
	if _, err := json.Marshal(r.Records); err != nil {
		t.Fatal(err)
	}
}

func navClient(t *testing.T, body string) (*gc.Client, *int, qs.ETFDailyQuery) {
	t.Helper()
	n := 0
	c, err := qs.NewClient(qs.Config{Products: []qs.Product{qs.ETFNetValues}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil), Transport: transport(func(r *http.Request) (*http.Response, error) {
		n++
		if r.Method != "GET" || r.URL.Path != "/v1/etf/nav" || r.Header.Get("X-API-Key") != secret || r.URL.Query().Encode() != "end_date=20250418&start_date=20250415&symbol=159915.SZ" {
			t.Fatal("请求偏离范围")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	q := qs.ETFDailyQuery{ID: model.InstrumentID{Market: "CN", Asset: model.AssetETF, Venue: "XSHE", Code: "159915"}, Currency: "CNY", Days: []model.Date{"2025-04-15", "2025-04-16", "2025-04-17", "2025-04-18"}}

	return c, &n, q
}

func TestETFNAVUpcomingAnnouncement(t *testing.T) {
	c, _, q := navClient(t, `[{"symbol":"159915.SZ","nav_date":"20250415","ann_date":"20250416","unit_nav":1,"accum_nav":1.2},{"symbol":"159915.SZ","nav_date":"20250418","ann_date":"20990101","unit_nav":1,"accum_nav":1.2}]`)
	q.Days = []model.Date{"2025-04-15", "2025-04-18"}
	r, err := gc.Query(t.Context(), c, qs.ETFNAVEndpoint(), selection, q)
	if !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || r.Records[1].Value.Announced != "2099-01-01" {
		t.Fatal(r, err)
	}
}
