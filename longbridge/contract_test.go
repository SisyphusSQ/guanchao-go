package longbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var (
	szID             = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}
	shID             = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600003"}
	first            = model.DateRange{Start: "2000-01-01", End: "2000-01-02"}
	request          = stock.DailyRequest{ID: szID, Dates: first}
	fixtureSelection = guanchao.Selection{Source: "fixture-history", Method: model.MethodOnline}
)

func exampleSpec(id model.InstrumentID) Specification {
	return Specification{ID: id, FinalDates: model.DateRange{Start: "2000-01-01", End: "2004-12-31"},
		Currency: model.CurrencyCNY, PriceUnit: model.UnitCurrency, VolumeUnit: model.UnitLot, SharesPerLot: 250,
		AmountUnit: model.UnitTenThousand, Evidence: "synthetic-1"}
}

func exampleConfig() Config {
	return Config{
		Region: Global, PageDays: 2, Specifications: []Specification{exampleSpec(szID), exampleSpec(shID)},
		Token: func(context.Context) (string, error) { return "synthetic-access", nil },
	}
}

// 仅测试编译。固定接往本地 Recorder，不允许替换传输，不修改任何准入状态。
// Suite 必须使用单独的合成来源。先调用正式取页逻辑，再核对并替换合成用例的出处标识。
type fixture struct{ p provider }

func (f fixture) FetchPage(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
	pg, err := f.p.fetch(ctx, q, cursor)
	if pg.Result.Completeness != "" {
		rename := func(m *model.Provenance) bool {
			if m == nil || m.Source != Source || m.Method != model.MethodOnline || m.Origin != model.OriginRaw {
				return false
			}
			m.Source = fixtureSelection.Source
			return true
		}
		if !rename(&pg.Result.Meta) {
			return guanchao.Page[stock.DailyInput]{}, model.ErrInvalidResult
		}
		for _, r := range pg.Result.Records {
			if !rename(r.Meta) {
				return guanchao.Page[stock.DailyInput]{}, model.ErrInvalidResult
			}
		}
	}
	return pg, err
}

type recorded struct {
	recorder *providertest.Recorder
	t        *testing.T
	inspect  func(*http.Request)
}

func (r recorded) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || req.URL.Path != historyPath || req.URL.Scheme != "https" || req.URL.RawQuery != "" ||
		req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Authorization") != "Bearer synthetic-access" {
		r.t.Error("请求目标、方法或认证头不符")
	}
	if r.inspect != nil {
		r.inspect(req)
	}
	return r.recorder.RoundTrip(req)
}

func offline(t *testing.T, cfg Config, rec *providertest.Recorder, inspect func(*http.Request)) *guanchao.Client {
	t.Helper()
	cfg.Transport = recorded{rec, t, inspect}
	p, h, err := configure(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.Source, h.Clock = fixtureSelection.Source, rec
	c := guanchao.NewClient(guanchao.WithHTTP(h))
	if err := guanchao.Register(c, stock.DailyEndpoint(), h.Source, model.MethodOnline, []guanchao.Scope{
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Granularity: "day"},
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Granularity: "day"},
	}, fixture{p}); err != nil {
		t.Fatal(err)
	}
	return c
}

func row(day string) string {
	d, _ := time.Parse(time.DateOnly, day)
	// 合成当地零点。成交额故意采用显式声明的万元，手股倍率也为人工规格。
	return fmt.Sprintf(`{"timestamp":"%d","trade_session":0,"open":"10.010","high":"10.58","low":"9.85","close":"10.30","turnover":"0.50025","volume":"2"}`, d.Add(-8*time.Hour).Unix())
}

func success(ticker string, rows ...string) string {
	return fmt.Sprintf(`{"code":0,"data":{"symbol":%q,"candlesticks":[%s]}}`, ticker, strings.Join(rows, ","))
}

func ok(body string) providertest.Reply { return providertest.Reply{Status: 200, Body: body} }

func TestOfflineSuite(t *testing.T) {
	one := row("2000-01-01")
	body := success("000008.SZ", one)
	suite := providertest.Suite[stock.DailyRequest, stock.DailyInput]{
		Endpoint: stock.DailyEndpoint(), Selection: fixtureSelection,
		Setup: func(rec *providertest.Recorder) (*guanchao.Client, error) {
			return offline(t, exampleConfig(), rec, nil), nil
		},
	}
	type tc = providertest.Case[stock.DailyRequest, stock.DailyInput]
	cases := []tc{
		{Name: "valid", Replies: []providertest.Reply{ok(body)}, WantState: model.Complete, WantRows: 1},
		{Name: "empty", Replies: []providertest.Reply{ok(success("000008.SZ"))}, WantState: model.Complete},
		{Name: "missing-code", Replies: []providertest.Reply{ok(`{"data":{}}`)}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "duplicate-code", Replies: []providertest.Reply{ok(`{"code":0,"code":301604}`)}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "unauthorized", Replies: []providertest.Reply{{Status: 401, Body: `{"code":401003}`}}, WantState: model.Failed, WantError: ErrExpired},
		{Name: "permission", Replies: []providertest.Reply{ok(`{"code":301604}`)}, WantState: model.Failed, WantError: ErrPermission},
		{Name: "quota", Replies: []providertest.Reply{ok(`{"code":301607}`)}, WantState: model.Failed, WantError: model.ErrQuota},
		{Name: "rate", Replies: []providertest.Reply{ok(`{"code":301606}`)}, WantState: model.Failed, WantError: model.ErrRateLimited},
		{Name: "no-quote", Replies: []providertest.Reply{ok(`{"code":301603}`)}, WantState: model.Failed, WantError: ErrNoQuote},
		{Name: "bad-symbol", Replies: []providertest.Reply{ok(success("600003.SH", one))}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "outside", Replies: []providertest.Reply{ok(success("000008.SZ", row("2000-01-03")))}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "adjusted", Replies: []providertest.Reply{ok(strings.Replace(body, `"trade_session":0`, `"adjust_type":1`, 1))}, WantState: model.Failed, WantError: stock.ErrPriceBasis},
		{Name: "session", Replies: []providertest.Reply{ok(strings.Replace(body, `"trade_session":0`, `"trade_session":100`, 1))}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "fractional-volume", Replies: []providertest.Reply{ok(strings.Replace(body, `"volume":"2"`, `"volume":"2.2"`, 1))}, WantState: model.Failed, WantError: model.ErrData},
		{Name: "non-string", Replies: []providertest.Reply{ok(strings.Replace(body, `"volume":"2"`, `"volume":2`, 1))}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "mixed", Replies: []providertest.Reply{ok(success("000008.SZ", one, `{"bad":1}`))}, WantState: model.Partial, WantRows: 1, WantError: model.ErrPartial},
		{Name: "redirect", Replies: []providertest.Reply{{Status: 302, Header: http.Header{"Location": {"https://invalid.example"}}}}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "transport", Replies: []providertest.Reply{{Err: io.ErrUnexpectedEOF}}, WantState: model.Failed, WantError: model.ErrTransport},
	}
	for i := range cases {
		cases[i].Request = request
	}
	if err := suite.Run(context.Background(), cases...); err != nil {
		t.Fatal(err)
	}
}

func TestPending(t *testing.T) {
	cfg := exampleConfig()
	rec := providertest.NewRecorder(time.Time{})
	cfg.Transport = rec
	cfg.Token = func(context.Context) (string, error) { t.Fatal("准入拒绝前读取令牌"); return "", nil }
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Capabilities(Source); len(got) != 2 || !got[0].Builtin || !got[1].Builtin {
		t.Fatal("来源注册不符")
	}
	_, err = stock.QueryDaily(context.Background(), c, guanchao.Selection{Source: Source, Method: model.MethodOnline, Use: admission.OwnInputs}, request)
	if !errors.Is(err, admission.ErrPending) || !errors.Is(err, model.ErrUnsupported) || len(rec.Calls()) > 0 {
		t.Fatal("待准入路径不得进入传输")
	}
}

func TestMappingAndWindows(t *testing.T) {
	q := stock.DailyRequest{ID: shID, Dates: model.DateRange{Start: "2000-01-01", End: "2000-01-05"}, Expected: []model.Date{"2000-01-01", "2000-01-02", "2000-01-05"}}
	rec := providertest.NewRecorder(time.Time{},
		ok(success("600003.SH", row("2000-01-02"), row("2000-01-01"))),
		ok(success("600003.SH")), ok(success("600003.SH", row("2000-01-05"))))
	cfg := exampleConfig()
	cfg.Region = Mainland
	var obs []Observation
	cfg.Observe = func(o Observation) { obs = append(obs, o) }
	var sent []dateRequest
	c := offline(t, cfg, rec, func(r *http.Request) {
		var fields map[string]any
		if r.URL.Host != "openapi.longbridge.cn" || json.NewDecoder(r.Body).Decode(&fields) != nil ||
			fields["symbol"] != "600003.SH" || fields["period"] != float64(1000) ||
			fields["query_type"] != float64(2) || fields["adjust_type"] != float64(0) || fields["trade_session"] != float64(0) {
			t.Fatal("HTTP 请求口径")
		}
		dates := fields["date_request"].(map[string]any)
		sent = append(sent, dateRequest{dates["start_date"].(string), dates["end_date"].(string)})
	})
	got, err := stock.QueryDaily(context.Background(), c, fixtureSelection, q)
	if err != nil || len(got.Result.Records) != 3 || !got.ExpectedChecked {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sent, []dateRequest{{"20000101", "20000102"}, {"20000103", "20000104"}, {"20000105", "20000105"}}) {
		t.Fatal("请求窗口未首尾相接")
	}
	calls := rec.Calls()
	if len(calls) != 3 || calls[2].At.Sub(calls[0].At) < time.Second {
		t.Fatal("跨页没有共享限速")
	}
	b := got.Result.Records[0].Value
	if b.Date != "2000-01-01" || b.Basis != stock.Unadjusted || b.Status != stock.Final || b.Open.Source.Number.String() != "10.010" ||
		b.Amount.Normalized.Number.String() != "5002.5" || b.Volume.Normalized.Number.String() != "500" || b.Volume.Spec == nil ||
		b.MaxRows != 1000 || b.Version != "longbridge-v1.synthetic-1" {
		t.Fatal("日期、精度、换算或来源依据错误")
	}
	if len(obs) != 3 || obs[2].Page != 3 || obs[2].Row != 1 || obs[2].Volume != "2" || obs[2].Timestamp == "" {
		t.Fatal("逐页核对依据错误")
	}
}
