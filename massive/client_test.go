package massive_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/massive"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	history = `{"ticker":"CLK0","date":"2020-04-20","product_code":"CL","trading_venue":"XNYM","type":null,"provider_id":null,"active":true,"first_trade_date":"2015-01-02","last_trade_date":"2020-04-21","settlement_date":"2020-04-21"}`
	oil     = `{"ticker":"CLK0","session_end_date":"2020-04-20","window_start":1587333600000000000,"open":12.50,"high":15,"low":-40,"close":-33.101,"settlement_price":-34.80,"volume":42,"transactions":39}`
	current = `{"ticker":"GCJ6","date":"2026-01-07","product_code":"GC","trading_venue":"XCEC","type":"single","provider_id":"example","active":true,"first_trade_date":"2024-01-02","last_trade_date":"2026-04-28","settlement_date":"2026-04-28"}`
)

var choice = gc.Selection{Source: massive.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
var crude = massive.Query{Ticker: "CLK0", Day: "2020-04-20", Delivery: "2020-05"}
var gold = massive.Query{Ticker: "GCJ6", Day: "2026-01-07", Delivery: "2026-04"}

type transport func(*http.Request) (int, string)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func envelope(row string) string { return `{"status":"OK","results":[` + row + `]}` }
func config(response transport) massive.Config {
	grants := []massive.Grant{}
	for _, p := range []massive.Product{massive.Contracts, massive.Sessions} {
		for _, v := range []model.Venue{massive.NYMEX, massive.COMEX} {
			grants = append(grants, massive.Grant{Product: p, Venue: v, CMENonDisplay: true})
		}
	}
	return massive.Config{Grants: grants, Environments: gc.Server | gc.Scheduled, Transport: response,
		Token: gc.NewTokenSource(gc.AccessToken{Value: "controlled-key"}, nil)}
}
func client(t *testing.T, cfg massive.Config) *gc.Client {
	t.Helper()
	c, err := massive.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOilSession(t *testing.T) {
	calls := 0
	c := client(t, config(func(r *http.Request) (int, string) {
		calls++
		if r.URL.Host != "api.massive.com" || r.URL.Scheme != "https" || r.Method != "GET" || strings.Contains(r.URL.String(), "controlled-key") || r.Header.Get("Authorization") != "Bearer controlled-key" {
			t.Fatal("目标或认证错误")
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/futures/v1/contracts":
			if q.Get("date") != "2020-04-20" || q.Get("ticker") != "CLK0" || q.Get("product_code") != "CL" {
				t.Fatal(q)
			}
			return 200, envelope(history)
		case "/futures/v1/aggs/CLK0":
			if q.Get("resolution") != "1session" || q.Get("window_start") != "2020-04-19" {
				t.Fatal(q)
			}
			return 200, envelope(oil)
		}
		t.Fatal("非预期请求")
		return 0, ""
	}))
	a, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, crude)
	if err != nil || len(a.Records) != 1 || calls != 1 {
		t.Fatal(err, a)
	}
	item := a.Records[0].Value
	if item.Zone != "America/Chicago" || item.Per != "barrel" || item.Size != 1000 || item.Currency != "USD" || *item.LastTrade != "2020-04-21" || item.Type != "" {
		t.Fatal(item)
	}
	b, err := gc.Query(t.Context(), c, massive.SessionEndpoint(), choice, item)
	if err != nil || len(b.Records) != 1 || calls != 2 || b.Meta.Delay != nil {
		t.Fatal(err, b)
	}
	v := b.Records[0].Value
	if v.Close.String() != "-33.101" || v.Settlement.String() != "-34.80" || *v.Volume != 42 || v.Day != crude.Day || v.Received != *b.Meta.Collected || v.WindowStart.Time().UTC().Hour() != 22 {
		t.Fatal(v)
	}
	day, err := model.DateAt(v.WindowStart.Time(), "Asia/Shanghai")
	if err != nil || day != "2020-04-20" {
		t.Fatal(day, err)
	}
	data, err := json.Marshal(b)
	if err != nil || json.Unmarshal(data, &b) != nil {
		t.Fatal(err)
	}
}

func TestPermissionsAndLimit(t *testing.T) {
	calls := 0
	cfg := config(func(*http.Request) (int, string) { calls++; return 200, envelope(history) })
	cfg.Grants = cfg.Grants[:1]
	cfg.Grants[0].CMENonDisplay = false
	if _, err := massive.NewClient(cfg); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	cfg.Grants[0].CMENonDisplay = true
	cfg.Environments = gc.Local
	if err := gc.Check(client(t, cfg), massive.ContractEndpoint(), choice, crude); err == nil {
		t.Fatal("仅本地权限")
	}
	cfg.Environments = gc.Server | gc.Scheduled
	c := client(t, cfg)
	if _, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, gold); err == nil || calls != 0 {
		t.Fatal(err, calls)
	}
	denied := choice
	denied.Use = ""
	if _, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), denied, crude); !errors.Is(err, model.ErrUnauthorized) || calls != 0 {
		t.Fatal(err, calls)
	}
	a, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, crude)
	if err != nil || len(a.Records) != 1 {
		t.Fatal(err)
	}
	item := a.Records[0].Value
	if _, err := gc.Query(t.Context(), c, massive.SessionEndpoint(), choice, item); err == nil || calls != 1 {
		t.Fatal(err, calls)
	}
	cfg.Grants = append(cfg.Grants, massive.Grant{Product: massive.Sessions, Venue: massive.NYMEX, CMENonDisplay: true})
	cfg.Windows = []gc.HTTPWindow{{Requests: 1, Period: time.Minute}}
	c = client(t, cfg)
	if _, err = gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, crude); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err = gc.Query(ctx, c, massive.SessionEndpoint(), choice, item); !errors.Is(err, model.ErrRateLimited) || calls != 2 {
		t.Fatal(err, calls)
	}
}

func TestRejection(t *testing.T) {
	for _, s := range []struct {
		code int
		body string
		want error
	}{
		{200, `{"status":"NOT_AUTHORIZED","error":"private"}`, model.ErrUnauthorized},
		{401, "private", model.ErrUnauthorized}, {403, "private", model.ErrUnauthorized},
		{429, "private", model.ErrRateLimited}, {200, envelope(""), model.ErrNotCovered},
		{200, `{"status":"OK","results":null}`, model.ErrProtocol},
		{200, envelope(history + "," + history), gc.ErrKeyConflict},
	} {
		calls := 0
		c := client(t, config(func(*http.Request) (int, string) { calls++; return s.code, s.body }))
		out, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, crude)
		if !errors.Is(err, s.want) || calls != 1 || len(out.Records) != 0 || strings.Contains(err.Error(), "private") {
			t.Fatal(s.code, err, calls)
		}
	}
}
