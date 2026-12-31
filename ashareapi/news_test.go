package ashareapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	newsSelection = guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	newsSH        = model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.VenueXSHG, Code: "600000"}
	newsSZ        = model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.VenueXSHE, Code: "000001"}
)

type accountTransport func(*http.Request) (*http.Response, error)

func (tr accountTransport) RoundTrip(r *http.Request) (*http.Response, error) { return tr(r) }

type accountReply struct {
	query  string
	status int
	body   string
}

func fixtureAccount(t *testing.T, p ashareapi.Product, replies ...accountReply) *guanchao.Client {
	t.Helper()
	const key = "fixture-private"
	count := 0
	tr := accountTransport(func(r *http.Request) (*http.Response, error) {
		if count >= len(replies) || r.Method != "GET" || r.URL.String() != "https://api.ashareapi.com/v1/"+replies[count].query || r.Header.Get("Authorization") != "Bearer "+key {
			t.Fatal("未声明请求、范围或凭据不符")
		}
		v := replies[count]
		count++
		return &http.Response{StatusCode: v.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(v.body))}, nil
	})
	t.Cleanup(func() {
		if count != len(replies) {
			t.Errorf("预期 %d 次，实发 %d 次", len(replies), count)
		}
	})
	cfg := ashareapi.AccountConfig{Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: key}, nil), Products: []ashareapi.Product{p}, Transport: tr}
	b, err := json.Marshal(cfg)
	if err != nil || strings.Contains(string(b)+fmt.Sprintf("%#v", cfg), key) {
		t.Fatal("配置输出泄露")
	}
	c, err := ashareapi.NewAccountClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const (
	newsHead    = `{"ok":true,"endpoint":"news","source":"multi","tier":"standard",`
	newsOne     = `{"id":"SN1","src":"测试来源","time":"2026-08-17 09:20:03","title":"模拟公司乙","typeStr":"栏目","url":"https://example.org/?token=private","text":"非目录"}`
	newsData    = `"data":[` + newsOne + `]}`
	newsRequest = "news?code=sh600000&limit=5"
)

func TestNewsStockMatches(t *testing.T) {
	third := newsSH
	third.Code = "601000"
	c := fixtureAccount(t, ashareapi.StockNews, accountReply{newsRequest, 200, newsHead + newsData},
		accountReply{"news?code=sh601000&limit=5", 200, `{"ok":false,"data":null}`},
		accountReply{"news?code=sz000001&limit=5", 200, newsHead + strings.Replace(newsData, `"id"`, `"symbol":"sz000001","id"`, 1)})
	q := ashareapi.StockNewsQuery{Stocks: []model.InstrumentID{newsSH, third, newsSZ}, Limit: 5}
	r, err := guanchao.Query(t.Context(), c, ashareapi.StockNewsEndpoint(), newsSelection, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 2 || len(r.Failures) != 1 || *r.Failures[0].Instrument != third {
		t.Fatal(err, r)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.ID != "SN1" || a.ID != b.ID || a.Requested != newsSH || b.Requested != newsSZ || a.Echoed || !b.Echoed || a.Publisher != "测试来源" ||
		a.RawTime != "2026-08-17 09:20:03" || a.Category != "栏目" || !a.HasLink || !a.Received.Time().Before(b.Received.Time()) ||
		r.Records[0].Meta.Collected.Time() != a.Received.Time() || r.Meta.Precision != model.PrecisionUnknown {
		t.Fatal(a, b)
	}
	wire, err := json.Marshal(r)
	if err != nil || strings.Contains(string(wire), "private") || strings.Contains(string(wire), "非目录") {
		t.Fatal("列表泄露", err)
	}
}

func TestNewsStops(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
		rows   int
	}{
		{403, "denied", model.ErrUnauthorized, 0},
		{429, "retry", model.ErrRateLimited, 0},
		{200, newsHead + `"reason":"upstream_rate_limited",` + newsData, model.ErrRateLimited, 1},
		{200, newsHead + `"retry_after_s":60,"data":[] }`, model.ErrRateLimited, 0},
		{200, strings.Replace(newsHead, "news", "notice", 1) + newsData, model.ErrProtocol, 0},
		{200, strings.Replace(newsHead, "standard", "free", 1) + newsData, model.ErrProtocol, 0},
		{200, strings.Replace(newsHead, "standard", " free ", 1) + newsData, model.ErrProtocol, 0},
		{200, strings.Replace(newsHead, "news", "notice", 1) + `"data":null}`, model.ErrProtocol, 0},
		{200, strings.Replace(newsHead, "standard", "free", 1) + `"data":null}`, model.ErrProtocol, 0},
		{200, strings.Replace(newsHead, "news", "notice", 1) + `"reason":"missing"}`, model.ErrProtocol, 0},
	} {
		c := fixtureAccount(t, ashareapi.StockNews, accountReply{newsRequest, tc.status, tc.body})
		q := ashareapi.StockNewsQuery{Stocks: []model.InstrumentID{newsSH, newsSZ}, Limit: 5}
		r, err := guanchao.Query(t.Context(), c, ashareapi.StockNewsEndpoint(), newsSelection, q)
		if !errors.Is(err, tc.want) || len(r.Records) != tc.rows || len(r.Failures) < 2 || r.Failures[len(r.Failures)-1].Object != "skipped" {
			t.Fatal(tc.want, r, err)
		}
	}
}

func TestNewsWindow(t *testing.T) {
	q := ashareapi.StockNewsQuery{Stocks: []model.InstrumentID{newsSH}, Limit: 2, ReportsOnly: true, Dates: &model.DateRange{Start: "2026-08-17", End: "2026-08-18"}}
	old := strings.Replace(strings.Replace(newsOne, "SN1", "SN2", 1), "08-17", "08-16", 1)
	c := fixtureAccount(t, ashareapi.StockNews, accountReply{"news?code=sh600000&limit=2&type=1", 200, newsHead + `"data":[` + old + "," + newsOne + `]}`})
	r, err := guanchao.Query(t.Context(), c, ashareapi.StockNewsEndpoint(), newsSelection, q)
	if !errors.Is(err, guanchao.ErrTruncated) || len(r.Records) != 1 || !r.Records[0].Value.ReportsOnly || r.Records[0].Value.ID != "SN1" {
		t.Fatal(r, err)
	}
	q = ashareapi.StockNewsQuery{Stocks: []model.InstrumentID{newsSH}, Limit: 5}
	bad := strings.Replace(old, `"id"`, `"code":"sz000001","id"`, 1)
	changed := strings.Replace(old, "公司乙", "公司甲", 1)
	c = fixtureAccount(t, ashareapi.StockNews, accountReply{newsRequest, 200, newsHead + `"data":[` + old + "," + newsOne + "," + bad + "," + changed + `]}`})
	r, err = guanchao.Query(t.Context(), c, ashareapi.StockNewsEndpoint(), newsSelection, q)
	if !errors.Is(err, guanchao.ErrKeyConflict) || !errors.Is(err, model.ErrProtocol) || len(r.Records) != 1 || r.Records[0].Value.ID != "SN1" {
		t.Fatal(r, err)
	}
}

func TestNewsOptIn(t *testing.T) {
	tr := accountTransport(func(*http.Request) (*http.Response, error) { t.Fatal("不应发送"); return nil, nil })
	if _, err := ashareapi.NewClient(ashareapi.Config{Transport: tr, Products: []ashareapi.Product{ashareapi.StockNews}}); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	c, err := ashareapi.NewAccountClient(ashareapi.AccountConfig{Transport: tr, Products: []ashareapi.Product{ashareapi.StockNews}})
	if err != nil {
		t.Fatal(err)
	}
	q := ashareapi.StockNewsQuery{Stocks: []model.InstrumentID{newsSH}, Limit: 5}
	if _, err := guanchao.Query(t.Context(), c, ashareapi.StockNewsEndpoint(), newsSelection, q); !errors.Is(err, guanchao.ErrCredentialMissing) {
		t.Fatal(err)
	}
	q.Stocks = append(q.Stocks, newsSH)
	if _, err := guanchao.Query(t.Context(), c, ashareapi.StockNewsEndpoint(), newsSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}

func TestNewsSuccessfulListingAndCooldown(t *testing.T) {
	q := ashareapi.StockNewsQuery{Stocks: []model.InstrumentID{newsSH}, Limit: 5}
	ep := ashareapi.StockNewsEndpoint()
	c := fixtureAccount(t, ashareapi.StockNews, accountReply{newsRequest, 200, newsHead + newsData})
	r, err := guanchao.Query(t.Context(), c, ep, newsSelection, q)
	if err != nil || r.Completeness != model.Complete || len(r.Records) != 1 || r.Meta.Collected == nil || r.Records[0].Value.Echoed {
		t.Fatal(r, err)
	}
	c = fixtureAccount(t, ashareapi.StockNews, accountReply{newsRequest, 200, newsHead + `"stale":true,"stale_age_s":72,"retry_after_s":60,` + newsData})
	r, err = guanchao.Query(t.Context(), c, ep, newsSelection, q)
	if !errors.Is(err, model.ErrRateLimited) || len(r.Records) != 1 || !r.Records[0].Value.ServiceStale || r.Records[0].Value.ServiceAge == nil {
		t.Fatal(r, err)
	}
	if _, err = guanchao.Query(t.Context(), c, ep, newsSelection, q); !errors.Is(err, model.ErrRateLimited) {
		t.Fatal(err)
	}
}
