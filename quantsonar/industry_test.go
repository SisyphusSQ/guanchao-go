package quantsonar_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
)

const pathA = `{"symbol":"600000.SH","name":"样例甲","l1_code":"A","l1_name":"示例","l2_code":"A2","l2_name":"二级","l3_code":"L","l3_name":"三级","new":1}`
const pathB = `{"symbol":"000001.SZ","name":"样例乙","l1_code":"B","l1_name":"示例","l2_code":"B2","l3_code":"M","l3_name":null}`

func industries(t *testing.T, body, want string, status int) (*gc.Client, *int) {
	t.Helper()
	sent := 0
	c, err := qs.NewClient(qs.Config{
		Products: []qs.Product{qs.Industries}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil),
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			sent++
			if r.URL.Path != "/v1/reference/industries" || r.URL.Query().Get("symbol") != want || r.Header.Get("X-API-Key") != secret || strings.Contains(r.URL.String(), secret) || r.Method != "GET" {
				t.Fatal("路由、标识或凭据错误")
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		}),
	}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &sent
}

func TestIndustryPaths(t *testing.T) {
	c, calls := industries(t, "["+pathA+"]", "600000.SH", 200)
	q := qs.IndustryQuery{ID: requested.ID}
	for _, bad := range []qs.IndustryQuery{{}, {All: true, ID: q.ID}, {ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Code: "000001", Asset: model.AssetIndex}}} {
		if _, err := gc.Query(t.Context(), c, qs.IndustryEndpoint(), selection, bad); err == nil || *calls != 0 {
			t.Fatal(err, *calls)
		}
	}
	r, err := gc.Query(t.Context(), c, qs.IndustryEndpoint(), selection, q)
	if err != nil || len(r.Records) != 1 || r.Meta.Precision != model.PrecisionUnknown || r.Meta.Collected == nil || r.Meta.Coverage.Dates != nil {
		t.Fatal(r, err)
	}
	p := r.Records[0].Value
	if p.ID != q.ID || p.Key.System != "申万" || p.Key.Kind != sector.Industry || p.Key.Version != "" || p.Nodes[1].Parent != "A" || p.Nodes[2].Parent != "A2" || p.Nodes[2].Code != "L" {
		t.Fatal(p)
	}
	for _, code := range []string{"A", "A2", "L"} {
		c, n := industries(t, "["+pathA+","+pathB+"]", "", 200)
		out, err := gc.Query(t.Context(), c, qs.IndustryEndpoint(), selection, qs.IndustryQuery{All: true, Code: code})
		if !errors.Is(err, qs.ErrUnverifiedIndustries) || !errors.Is(err, model.ErrPartial) || len(out.Records) != 1 || out.Records[0].Value != p || *n != 1 {
			t.Fatal(out, err)
		}
		if _, err := json.Marshal(out); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIndustryUnmatchedCode(t *testing.T) {
	c, _ := industries(t, "["+pathA+"]", "", 200)
	r, err := gc.Query(t.Context(), c, qs.IndustryEndpoint(), selection, qs.IndustryQuery{All: true, Code: "absent"})
	if !errors.Is(err, model.ErrNotCovered) || r.Completeness != model.NotCovered || r.Empty() {
		t.Fatal(r, err)
	}
}

func TestIndustryBoundaries(t *testing.T) {
	q := qs.IndustryQuery{ID: requested.ID}
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{401, secret, model.ErrUnauthorized}, {403, secret, gc.ErrPermissionDenied}, {429, secret, model.ErrRateLimited},
		{200, "[]", model.ErrNotCovered}, {200, "[" + pathB + "]", model.ErrProtocol},
		{200, "[" + strings.Replace(pathA, `"symbol"`, `"symbol":"000001.SZ","symbol"`, 1) + "]", model.ErrProtocol},
		{200, "[" + strings.Replace(pathA, `"A2"`, "null", 1) + "]", model.ErrData},
	} {
		c, n := industries(t, tc.body, "600000.SH", tc.status)
		r, err := gc.Query(t.Context(), c, qs.IndustryEndpoint(), selection, q)
		if !errors.Is(err, tc.want) || len(r.Records) != 0 || *n != 1 {
			t.Fatal(err, r)
		}
	}
}

func TestIndustryIsolation(t *testing.T) {
	for _, tc := range []struct {
		row  string
		want error
	}{
		{strings.Replace(pathA, `"A2"`, `"changed"`, 1), model.ErrVersionConflict},
		{strings.Replace(pathA, `"三级"`, `"other"`, 1), model.ErrVersionConflict},
		{pathA, gc.ErrKeyConflict},
	} {
		row := tc.row
		if tc.want != gc.ErrKeyConflict {
			row = strings.Replace(row, "600000.SH", "920191.BJ", 1)
		}
		c, _ := industries(t, "["+pathA+","+row+","+pathB+"]", "", 200)
		r, err := gc.Query(t.Context(), c, qs.IndustryEndpoint(), selection, qs.IndustryQuery{All: true})
		if !errors.Is(err, tc.want) || len(r.Records) != 1 || r.Records[0].Value.Symbol != "000001.SZ" || r.Records[0].Value.Nodes[2].Name != "" {
			t.Fatal(err, r)
		}
	}
}

func TestFreeQuota(t *testing.T) {
	for _, tc := range []struct {
		name    string
		windows []gc.HTTPWindow
		limit   int
		free    qs.Product
	}{
		{"mixed", []gc.HTTPWindow{{Requests: 9999, Period: time.Hour}}, 100, qs.Industries},
		{"index", nil, 100, qs.IndexDaily},
		{"tighter", []gc.HTTPWindow{{Requests: 2, Period: time.Hour}}, 2, qs.Industries},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var sent int
				var last time.Time
				c, err := qs.NewClient(qs.Config{Products: []qs.Product{qs.Dividends, tc.free}, Windows: tc.windows, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil),
					Transport: transport(func(r *http.Request) (*http.Response, error) {
						if time.Since(last) < 2*time.Second {
							t.Fatal("未共享免费限额")
						}
						sent++
						last = time.Now()
						return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[]"))}, nil
					}),
				})
				if err != nil {
					t.Fatal(err)
				}
				for i := 0; i <= tc.limit; i++ {
					if i%2 == 0 && tc.free == qs.IndexDaily {
						_, err = gc.Query(t.Context(), c, qs.IndexDailyEndpoint(), selection, indexDay)
					} else if i%2 == 0 {
						_, err = gc.Query(t.Context(), c, qs.IndustryEndpoint(), selection, qs.IndustryQuery{ID: requested.ID})
					} else {
						_, err = gc.Query(t.Context(), c, qs.DividendEndpoint(), selection, requested)
					}
					if i < tc.limit && !errors.Is(err, model.ErrNotCovered) {
						t.Fatalf("request %d: %v", i, err)
					}
				}
				if sent != tc.limit || !errors.Is(err, model.ErrRateLimited) {
					t.Fatal(sent, err)
				}
			})
		})
	}
}
