package moomoo_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moomoo"
)

var selected = gc.Selection{Source: moomoo.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
var q = moomoo.BuybackQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000925"}, Limit: 4}

const token = "controlled-private"
const next = "controlled-next&1"

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func client(t *testing.T, key string, responses []string, opts ...gc.Option) (*gc.Client, *int) {
	t.Helper()
	calls := 0
	tr := transport(func(r *http.Request) (*http.Response, error) {
		if calls >= len(responses) {
			t.Fatal("超出预期调用")
		}
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "webapi.moomoo.com" || r.URL.Path != "/api/v1.0/quote/SZ.000925/corporate-actions/buybacks" || r.Header.Get("Authorization") != "Bearer "+token || r.URL.Query().Get("limit") != "4" {
			t.Fatal("来源、路径或鉴权不符")
		}
		expected := ""
		if calls > 0 {
			expected = next
		}
		if r.URL.Query().Get("next_key") != expected {
			t.Fatal("游标错误")
		}
		body := responses[calls]
		calls++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	cfg := moomoo.Config{Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Windows: []gc.HTTPWindow{{Requests: 4, Period: time.Minute}}}
	opts = append(opts, gc.WithEnvironment(gc.Server|gc.Scheduled))
	c, err := moomoo.NewClient(cfg, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c, &calls
}
func run(t *testing.T, c *gc.Client) (model.Result[moomoo.Buyback], error) {
	t.Helper()
	r, err := gc.Query(context.Background(), c, moomoo.BuybackEndpoint(), selected, q)
	raw, _ := json.Marshal(r)
	view := fmt.Sprintf("%v%#v%#v%s", err, err, r, raw)
	if strings.Contains(view, token) || strings.Contains(view, next) {
		t.Fatal("敏感值进入结果")
	}
	return r, err
}

func page(rows string, more bool) string {
	key := "-1"
	if more {
		key = next
	}
	return fmt.Sprintf(`{"ret_code":0,"new":true,"data":{"a_buy_back_list":%s,"hk_buy_back_list":null},"pagination":{"has_more":%t,"next_key":%q}}`, rows, more, key)
}

const plan = `{"advance_date":1704124800000,"advance_date_str":"2024-01-02","event_proce_desc":"proposal","value_floor":10000.00,"volume_ceiling":1000,"buy_back_money":null}`
const done = `{"event_proce_desc":"finished","buy_back_sum":600,"buy_back_money":5900.1200,"percentage":0.0028,"end_date_str":"2024-03-11","change_reg_date_str":"2024-03-13"}`

func TestReports(t *testing.T) {
	c, _ := client(t, token, []string{page("["+plan+","+done+"]", false)})
	r, err := run(t, c)
	if err != nil || len(r.Records) != 2 || r.Meta.Collected == nil || r.Meta.Source != moomoo.Source {
		t.Fatalf("%+v %v", r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Proposal != "2024-01-02" || a.PlannedShares.Ceiling.String() != "1000" || a.PlannedAmount.Floor.String() != "10000.00" || a.Shares != nil || a.Amount != nil || b.Shares.String() != "600" || b.Amount.String() != "5900.1200" || b.Percent.String() != "0.0028" || b.End != "2024-03-11" || b.Registered != "2024-03-13" || b.PlannedShares.Floor != nil {
		t.Fatal("原报口径或缺失处理错误")
	}
}

func TestBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		keep       int
		kind       error
	}{
		{"null", page("null", false), 0, model.ErrNotCovered},
		{"empty", page("[]", false), 0, nil},
		{"wrong-market", strings.Replace(page("[]", false), "null", "[{}]", 1), 0, model.ErrProtocol},
		{"date-conflict", page("["+done+","+strings.Replace(plan, "2024-01-02", "2024-01-03", 1)+"]", false), 1, moomoo.ErrConflict},
		{"bounds-conflict", page(`[{"price_floor":12,"price_ceiling":9}]`, false), 1, moomoo.ErrConflict},
		{"bad-shares", page(`[{"buy_back_sum":1.25}]`, false), 0, model.ErrData},
		{"lost-fields", page(`[{"unknown":12}]`, false), 0, model.ErrProtocol},
		{"bad-cursor", strings.Replace(page("["+done+"]", true), next, "-1", 1), 0, gc.ErrCursor},
		{"missing-code", `{"data":{}}`, 0, model.ErrProtocol},
		{"denied", `{"ret_code":-9,"ret_msg":"controlled-private"}`, 0, model.ErrUnauthorized},
		{"limited", `{"ret_code":-11}`, 0, model.ErrRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := client(t, token, []string{tc.body})
			r, err := run(t, c)
			if len(r.Records) != tc.keep || !errors.Is(err, tc.kind) {
				t.Fatalf("%v %v", r, err)
			}
		})
	}
}

func TestStopOrContinue(t *testing.T) {
	first := page("["+plan+"]", true)
	for _, tc := range []struct {
		name, second string
		want         int
		kind         error
	}{
		{"budget", "", 1, gc.ErrPageLimit},
		{"repeat", first, 1, gc.ErrCursor},
		{"stop", `{"ret_code":-9}`, 1, model.ErrUnauthorized},
		{"no-snapshot", page("["+done+"]", false), 2, moomoo.ErrUnversioned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replies := []string{first}
			var opts []gc.Option
			if tc.second != "" {
				replies = append(replies, tc.second)
				opts = append(opts, gc.WithPageLimit(2))
			}
			c, calls := client(t, token, replies, opts...)
			r, err := run(t, c)
			if len(r.Records) != tc.want || *calls != len(replies) || r.Completeness != model.Partial || !errors.Is(err, tc.kind) {
				t.Fatalf("%v %v", r, err)
			}
			if tc.want == 2 && (r.Records[1].Meta == nil || r.Records[1].Meta.Collected == nil) {
				t.Fatal("续页没有单独采集时间")
			}
		})
	}
}

func TestNoRequest(t *testing.T) {
	c, _ := client(t, "", nil)
	if _, err := run(t, c); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	c, _ = client(t, token, nil)
	bad := q
	bad.Limit = 51
	if _, err := gc.Query(context.Background(), c, moomoo.BuybackEndpoint(), selected, bad); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	bad = q
	bad.ID.Venue = "BJSE"
	bad.ID.Code = "920002"
	if _, err := gc.Query(context.Background(), c, moomoo.BuybackEndpoint(), selected, bad); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}
