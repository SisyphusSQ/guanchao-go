package quantsonar_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

var indexDay = qs.IndexQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetIndex, Code: "000300"}, Day: "2024-06-21"}

const idxRow = `{"symbol":"000300.SH","trade_date":"20240621","con_symbol":"600000.SH","con_name":"示例","weight":2.30,"additional":null}`

func indexClient(t *testing.T, product qs.Product, path string, status int, body string) (*gc.Client, *int) {
	t.Helper()
	sent := 0
	c, err := qs.NewClient(qs.Config{Products: []qs.Product{product}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil), Transport: transport(func(r *http.Request) (*http.Response, error) {
		sent++
		p := r.URL.Query()
		if r.URL.Path != "/v1/indices/"+path || r.Method != "GET" || p.Get("trade_date") != "20240621" || p.Get("symbol") != "000300.SH" || p.Has("start_date") || r.Header.Get("X-API-Key") != secret {
			t.Fatal("指数身份、业务日期或认证不符")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &sent
}

func TestIndexWeights(t *testing.T) {
	rows := []string{idxRow}
	for _, tc := range []struct{ code, value string }{
		{"000001.SZ", "0"}, {"920001.BJ", "null"}, {"600001.SH", `"private-data"`},
		{"600002.SH", "null"}, {"600002.SH", "1"},
	} {
		rows = append(rows, strings.NewReplacer("600000.SH", tc.code, "2.30", tc.value).Replace(idxRow))
	}
	rows = append(rows, strings.Replace(idxRow, "20240621", "20240620", 1), strings.Replace(idxRow, "000300.SH", "399300.SZ", 1), strings.Replace(idxRow, "600000.SH", "600000", 1))
	c, sent := indexClient(t, qs.IndexWeights, "index-weight", 200, "["+strings.Join(rows, ",")+"]")
	bad := indexDay
	bad.ID.Asset = model.AssetStock
	if _, err := gc.Query(t.Context(), c, qs.IndexWeightEndpoint(), selection, bad); !errors.Is(err, model.ErrInvalidRequest) || *sent != 0 {
		t.Fatal(err, *sent)
	}
	r, err := gc.Query(t.Context(), c, qs.IndexWeightEndpoint(), selection, indexDay)
	for _, e := range []error{model.ErrPartial, qs.ErrUnverifiedIndexWeights, index.MissingWeight, index.InvalidWeight, gc.ErrKeyConflict, model.ErrProtocol} {
		if !errors.Is(err, e) {
			t.Fatal(e, err)
		}
	}
	if len(r.Records) != 4 || len(r.Failures) != 8 || r.Meta.Collected == nil || *sent != 1 {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Row != 1 || b.Row != 2 || a.IndexQuery != indexDay || a.Symbol != "000300.SH" || a.Zone != "Asia/Shanghai" || a.Constituent != requested.ID || a.Name != "示例" || a.Weight.Unit != model.UnitPercent || a.Weight.Number.String() != "2.30" || b.Weight.Number.String() != "0" || r.Records[2].Value.Weight != nil || r.Records[3].Value.Weight != nil {
		t.Fatal(r)
	}
	v, e := a.Weight.Convert(model.UnitRatio, nil)
	if e != nil || v.Normalized.Number.String() != "0.0230" {
		t.Fatal(v, e)
	}
	raw, e := json.Marshal(r)
	if e != nil || strings.Contains(string(raw), "private-data") {
		t.Fatal(e)
	}
}

func TestIndexWeightCoverage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"empty", 200, "[]", model.ErrNotCovered},
		{"duplicate", 200, "[" + idxRow + "," + idxRow + "]", gc.ErrKeyConflict},
		{"limit", 200, "[" + strings.Repeat(idxRow+",", 5999) + idxRow + "]", gc.ErrTruncated},
		{"denied", 403, "", model.ErrUnauthorized},
		{"rate", 429, "", model.ErrRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, sent := indexClient(t, qs.IndexWeights, "index-weight", tc.status, tc.body)
			r, err := gc.Query(t.Context(), c, qs.IndexWeightEndpoint(), selection, indexDay)
			if !errors.Is(err, tc.want) || *sent != 1 || len(r.Records) != 0 {
				t.Fatal(r, err)
			}
		})
	}
}
