package quantsonar_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	g "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestLimitList(t *testing.T) {
	const up = `{"trade_date":"20260227","symbol":"600000.SH","limit":"U","close":11,"pct_chg":10,"turnover_ratio":0,"amount":1.25,"limit_amount":0.50,"fd_amount":null,"float_mv":1100,"first_time":"093315","open_times":0}`
	const down = `{"trade_date":"20260227","symbol":"000001.SZ","limit":"D","close":9,"pct_chg":-10}`
	const broken = `{"trade_date":"20260227","symbol":"920001.BJ","limit":"Z","close":null}`
	for _, tc := range []struct {
		name             string
		kind             qs.LimitType
		data             string
		status, wantRows int
		want             error
	}{
		{"up", qs.LimitUp, up, 200, 1, qs.ErrLimitCoverage},
		{"down", qs.LimitDown, down, 200, 1, qs.ErrLimitCoverage},
		{"broken", qs.LimitBroken, broken, 200, 1, model.ErrNotCovered},
		{"empty", qs.LimitDown, "", 200, 0, model.ErrNotCovered},
		{"day", qs.LimitUp, up + "," + strings.Replace(up, "20260227", "20260226", 1), 200, 1, model.ErrProtocol},
		{"kind", qs.LimitDown, down + "," + up, 200, 1, model.ErrProtocol},
		{"repeat", qs.LimitUp, up + "," + up, 200, 2, g.ErrKeyConflict},
		{"denied", qs.LimitBroken, "", 403, 0, model.ErrUnauthorized},
		{"rate", qs.LimitUp, "", 429, 0, model.ErrRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			tr := transport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.String() != "https://quantsonar.com/v1/market/limit-list?limit_type="+string(tc.kind)+"&trade_date=20260227" || req.Method != "GET" || req.Header.Get("X-Api-Key") != secret {
					t.Fatal("请求范围或凭据")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader("[" + tc.data + "]"))}, nil
			})
			c, e := qs.NewClient(qs.Config{Products: []qs.Product{qs.LimitLists}, Token: g.NewTokenSource(g.AccessToken{Value: secret}, nil), Transport: tr}, g.WithEnvironment(g.Server|g.Scheduled))
			if e != nil {
				t.Fatal(e)
			}
			ep := qs.LimitListEndpoint()
			q := qs.LimitListQuery{Day: "2026-02-27", Type: tc.kind}
			if _, e := g.Query(t.Context(), c, ep, selection, q); !errors.Is(e, model.ErrInvalidRequest) || calls != 0 {
				t.Fatal(e)
			}
			q.ConfirmedCNY = true
			r, e := g.Query(t.Context(), c, ep, selection, q)
			if !errors.Is(e, tc.want) || len(r.Records) != tc.wantRows || calls != 1 {
				t.Fatal(r, e, calls)
			}
			if tc.wantRows > 0 && (r.Completeness != model.Partial || r.Meta.Collected == nil || !errors.Is(e, qs.ErrLimitCoverage)) {
				t.Fatal(r, e)
			}
			if tc.name == "up" {
				v := r.Records[0].Value
				if v.Amount.Number.String() != "1.25" || v.Amount.Unit != model.UnitThousand || v.LimitAmount.Number.String() != "0.50" || v.FloatValue.Unit != model.UnitTenThousand || v.OrderAmount.Missing != model.MissingEmpty || v.TotalValue != nil || *v.OpenCount != 0 || v.ChangePercent.Unit != model.UnitPercent || v.FirstTime != "093315" {
					t.Fatal(v)
				}
			}
		})
	}
}
