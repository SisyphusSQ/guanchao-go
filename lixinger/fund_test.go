package lixinger_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func fundClient(t *testing.T, p lx.Product, codes lx.FundCodes, bodies ...string) (*gc.Client, *int) {
	t.Helper()
	n := 0
	c, err := lx.NewClient(lx.Config{
		Token:    gc.NewTokenSource(gc.AccessToken{Value: key}, nil),
		Products: []lx.Product{p, lx.EquityChanges}, Windows: []gc.HTTPWindow{{Requests: len(bodies), Period: time.Hour}},
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			var req struct {
				Token      string
				PageIndex  *int
				StockCodes []string
			}
			if n >= len(bodies) || r.URL.String() != "https://open.lixinger.com/api/cn/"+string(p) || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Token != key {
				t.Fatal("产品或令牌不符")
			}
			if !slices.Equal(req.StockCodes, codes) || codes == nil && (req.PageIndex == nil || *req.PageIndex != n) || codes != nil && req.PageIndex != nil {
				t.Fatal("代码与页号范围错误")
			}
			body := bodies[n]
			n++
			status := http.StatusOK
			if body == "denied" {
				status = http.StatusForbidden
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		}),
	}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &n
}

func TestFundReferences(t *testing.T) {
	codes := lx.FundCodes{"161725", "012414"}
	c, n := fundClient(t, lx.Funds, codes, `{"code":1,"data":[{"stockCode":"012414","name":"同名","exchange":"jj","areaCode":"cn","inceptionDate":"2021-05-17T16:00:00Z"},{"stockCode":"161725","name":"同名","fundSecondLevel":"company"}]}`)
	for _, q := range []lx.FundQuery{{}, {Codes: lx.FundCodes{}}, {Codes: lx.FundCodes{"012414", "012414"}}, {Codes: lx.FundCodes{"161725.SZ"}}, {Codes: codes, MaxPages: 5}} {
		if _, err := gc.Query(t.Context(), c, lx.FundEndpoint(), sel, q); !errors.Is(err, model.ErrInvalidRequest) || *n != 0 {
			t.Fatal(err)
		}
	}
	if _, err := gc.Query(t.Context(), c, lx.FundProfileEndpoint(), sel, codes); !errors.Is(err, model.ErrUnsupported) || *n != 0 {
		t.Fatal(err)
	}
	r, err := gc.Query(t.Context(), c, lx.FundEndpoint(), sel, lx.FundQuery{Codes: codes})
	if err != nil || len(r.Records) != 2 || *n != 1 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Code != "012414" || a.Exchange != "jj" || a.Inception != "2021-05-18" || a.Total != nil || b.SecondLevel != "company" || b.Code != "161725" || a.Name != b.Name {
		t.Fatal(a, b)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	if _, err := gc.Query(t.Context(), c, lx.EquityChangeEndpoint(), sel, ask); !errors.Is(err, model.ErrRateLimited) || *n != 1 {
		t.Fatal("账户额度未共享", err)
	}
}

func TestFundProfile(t *testing.T) {
	codes := lx.FundCodes{"161725", "012414", "000001"}
	c, _ := fundClient(t, lx.FundProfiles, codes, `{"code":1,"data":[{"stockCode":"161725","m_stock_code":"161725","s_f_stock_codes":["161725","012414"],"feeder_funds":["000001"],"date":"2026-09-30","e_t_short_name":"示例"},{"stockCode":"000001"},{"stockCode":"000002"}]}`)
	r, err := gc.Query(t.Context(), c, lx.FundProfileEndpoint(), sel, codes)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrProtocol) || len(r.Records) != 2 || len(r.Failures) != 3 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.MainCode != "161725" || v.ExchangeName != "示例" || v.ReportDay != "2026-09-30" || !slices.Equal(v.SubCodes, []string{"161725", "012414"}) || r.Records[1].Value.MainCode != "" {
		t.Fatal(v)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestFundPages(t *testing.T) {
	var data []string
	for i := range 500 {
		data = append(data, fmt.Sprintf(`{"stockCode":"%06d"}`, i))
	}
	first := `{"code":1,"total":501,"data":[` + strings.Join(data, ",") + `]}`
	for _, tc := range []struct {
		name   string
		pages  int
		bodies []string
		count  int
		want   error
	}{
		{"complete", 1, []string{`{"code":1,"total":1,"data":[{"stockCode":"000001"}]}`}, 1, nil},
		{"empty", 1, []string{`{"code":1,"total":0,"data":[]}`}, 0, nil},
		{"no-total", 2, []string{`{"code":1,"data":[{"stockCode":"000001"}]}`}, 1, gc.ErrTruncated},
		{"short", 2, []string{`{"code":1,"total":2,"data":[{"stockCode":"000001"}]}`}, 1, gc.ErrTruncated},
		{"limit", 1, []string{first}, 500, gc.ErrPageLimit},
		{"unstable", 2, []string{first, `{"code":1,"total":501,"data":[{"stockCode":"999999"}]}`}, 501, lx.ErrFundSnapshot},
		{"change", 3, []string{first, `{"code":1,"total":502,"data":[{"stockCode":"999999"}]}`}, 501, gc.ErrSnapshotChanged},
		{"repeat", 2, []string{first, `{"code":1,"total":501,"data":[{"stockCode":"000001"}]}`}, 499, gc.ErrKeyConflict},
		{"denied", 3, []string{first, "denied"}, 500, gc.ErrPermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, n := fundClient(t, lx.Funds, nil, tc.bodies...)
			r, err := gc.Query(t.Context(), c, lx.FundEndpoint(), sel, lx.FundQuery{MaxPages: tc.pages})
			if !errors.Is(err, tc.want) || len(r.Records) != tc.count || *n != len(tc.bodies) || tc.want != nil && !errors.Is(err, model.ErrPartial) {
				t.Fatal(err, len(r.Records), *n)
			}
			if tc.count == 501 {
				last := r.Records[500]
				if last.Meta.Collected == nil || last.Value.PageIndex != 1 || last.Value.Row != 1 || last.Value.Total == nil || r.Records[0].Meta.Collected == last.Meta.Collected {
					t.Fatal(last)
				}
			}
		})
	}
}
