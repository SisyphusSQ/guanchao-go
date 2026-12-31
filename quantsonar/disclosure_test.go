package quantsonar_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestDisclosureDates(t *testing.T) {
	const plan = `{"symbol":"600000.SH","end_date":"20250331","ann_date":"20250410","pre_date":"20250429","actual_date":null}`
	const real = `{"symbol":"600000.SH","end_date":"20250331","pre_date":"20250429","actual_date":"20250425","modify_date":"20250516"}`
	for _, actual := range []model.Date{"", "2025-04-25"} {
		cfg := qs.Config{Products: []qs.Product{qs.DisclosureDates}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil)}
		cfg.Transport = transport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != "/v1/financials/disclosure-date" || req.URL.Query().Get("symbol") != "600000.SH" ||
				req.URL.Query().Get("actual_date") != strings.ReplaceAll(string(actual), "-", "") || req.Header.Get("X-API-Key") != secret {
				t.Fatal("请求口径不符")
			}
			body := "[" + real + "," + plan + "]"
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		c, err := qs.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		r, err := gc.Query(t.Context(), c, qs.DisclosureDateEndpoint(), selection, qs.DisclosureDateQuery{ID: requested.ID, Actual: actual})
		if actual == "" {
			if err != nil || len(r.Records) != 2 || r.Records[1].Value.Actual != "" || r.Records[1].Value.Announced != "2025-04-10" {
				t.Fatal(r, err)
			}
		} else if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 {
			t.Fatal(r, err)
		}
		v := r.Records[0].Value
		if v.Actual != "2025-04-25" || v.Planned != "2025-04-29" || v.Modified != "2025-05-16" || r.Meta.Collected == nil {
			t.Fatal(v)
		}
	}
}
