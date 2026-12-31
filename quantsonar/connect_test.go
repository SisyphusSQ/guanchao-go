package quantsonar_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	g "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func connectClient(t *testing.T, p qs.Product, expected string, status int, data string) *g.Client {
	t.Helper()
	token := g.AccessToken{Value: secret}
	if status == 0 {
		token.ExpiresAt = time.Unix(1, 0)
	}
	calls := 0
	tr := transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if status == 0 || calls > 1 || req.Method != "GET" || req.URL.String() != "https://quantsonar.com/v1/flows/"+expected || req.Header.Get("X-Api-Key") != secret {
			t.Fatal("请求范围、次数或凭据")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("[" + data + "]"))}, nil
	})
	c, e := qs.NewClient(qs.Config{Products: []qs.Product{p}, Token: g.NewTokenSource(token, nil), Transport: tr}, g.WithEnvironment(g.Server|g.Scheduled))
	if e != nil {
		t.Fatal(e)
	}
	return c
}

func TestConnectOriginalFunds(t *testing.T) {
	const original = `{"trade_date":"20240816","hgt_ss":-0.25,"hgt_sz":0,"ggt_ss":12,"ggt_sz":13,"north_money":9007199254740993,"south_money":2.80}`
	const later = `{"trade_date":"20240819","ggt_ss":10,"ggt_sz":null,"south_money":"bad"}`
	c := connectClient(t, qs.ConnectFunds, "moneyflow-hsgt?end_date=20240819&start_date=20240816", 200, original+","+later)
	dates := model.DateRange{Start: "2024-08-16", End: "2024-08-19"}
	r, e := g.Query(t.Context(), c, qs.ConnectFundsEndpoint(), selection, dates)
	if !errors.Is(e, qs.ErrConnectBasis) || !errors.Is(e, model.ErrTimeUncertain) || !errors.Is(e, model.ErrData) || r.Meta.Collected == nil || r.Completeness != model.Partial || len(r.Records) != 2 {
		t.Fatal(r, e)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.ShanghaiNorth.String() != "-0.25" || a.ShenzhenNorth.Sign() != 0 || a.ShanghaiSouth.String() != "12" || a.ShenzhenSouth.String() != "13" || a.NorthMoney.String() != "9007199254740993" || a.SouthMoney.String() != "2.80" {
		t.Fatal(a)
	}
	if b.TradeDate != dates.End || b.ShanghaiSouth.String() != "10" || b.ShenzhenNorth != nil || b.ShenzhenSouth != nil || b.NorthMoney != nil || b.SouthMoney != nil {
		t.Fatal(b)
	}
}

func TestConnectHoldingRegimes(t *testing.T) {
	const old = `{"trade_date":"20240816","exchange":"SH","symbol":"600000.SH","name":"A","vol":0,"ratio":0}`
	const newRow = `{"trade_date":"20240930","exchange":"SH","symbol":"600000.SH","name":"A","vol":300.0,"ratio":null}`
	q := qs.ConnectHoldingQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Code: "600000", Asset: model.AssetStock}, Dates: model.DateRange{Start: "2024-08-16", End: "2024-10-10"}}
	c := connectClient(t, qs.NorthboundHoldings, "northbound-holdings?end_date=20241010&start_date=20240816&symbol=600000.SH", 200, old+","+newRow)
	r, e := g.Query(t.Context(), c, qs.NorthboundHoldingsEndpoint(), selection, q)
	if !errors.Is(e, model.ErrTimeUncertain) || !errors.Is(e, qs.ErrConnectBasis) || r.Completeness != model.Partial || len(r.Records) != 2 {
		t.Fatal(r, e)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Disclosure.HoldingFrequency != flow.Daily || a.Shares.Unit != model.UnitShare || a.Shares.Number.Sign() != 0 || a.RatioPercent.Unit != model.UnitPercent || a.RatioPercent.Number.Sign() != 0 {
		t.Fatal(a)
	}
	if b.Disclosure.Channel != flow.ShanghaiNorth || b.Disclosure.HoldingFrequency != flow.Quarterly || b.Disclosure.HoldingTradingDay != 5 || b.Shares.Number.String() != "300.0" || b.RatioPercent.Missing != model.MissingEmpty {
		t.Fatal(b)
	}
}

func TestConnectSeparateSouthboundChannels(t *testing.T) {
	const sh = `{"trade_date":"20240819","symbol":"00700","name":"T","exchange":"SH","vol":300,"ratio":1.5}`
	const sz = `{"trade_date":"20240819","symbol":"00700","name":"T","exchange":"SZ","vol":0.5,"ratio":100.1}`
	q := qs.ConnectHoldingQuery{ID: model.InstrumentID{Market: "HK", Venue: "XHKG", Code: "00700", Asset: model.AssetStock}, Symbol: "00700", Dates: model.DateRange{Start: "2024-08-19", End: "2024-08-19"}}
	ep := qs.SouthboundHoldingsEndpoint()
	c := connectClient(t, qs.SouthboundHoldings, "southbound-holdings?symbol=00700&trade_date=20240819", 200, sh+","+sz)
	for _, code := range []string{"", "600000.SH", "00701.HK"} {
		bad := q
		bad.Symbol = code
		if g.Check(c, ep, selection, bad) == nil {
			t.Fatal(code)
		}
	}
	if g.Check(c, qs.NorthboundHoldingsEndpoint(), selection, qs.ConnectHoldingQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetStock, Code: "000001"}, Dates: q.Dates}) == nil {
		t.Fatal("产品授权串用")
	}
	r, e := g.Query(t.Context(), c, ep, selection, q)
	if !errors.Is(e, model.ErrData) || !errors.Is(e, model.ErrTimeUncertain) || errors.Is(e, g.ErrKeyConflict) || len(r.Records) != 2 {
		t.Fatal(r, e)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Disclosure.Channel != flow.ShanghaiSouth || a.Disclosure.Zone != "Asia/Hong_Kong" || a.Shares.Number.String() != "300" || a.RatioPercent.Number.String() != "1.5" || b.Disclosure.Channel != flow.ShenzhenSouth || b.Shares != nil || b.RatioPercent != nil {
		t.Fatal(a, b)
	}
}

func TestConnectHolesAndStop(t *testing.T) {
	const row = `{"trade_date":"20240819","symbol":"000001.SZ","name":"B","exchange":"SZ","vol":20,"ratio":1.0}`
	q := qs.ConnectHoldingQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Code: "000001", Asset: model.AssetStock}, Dates: model.DateRange{Start: "2024-08-19", End: "2024-08-19"}}
	ep := qs.NorthboundHoldingsEndpoint()
	for _, tc := range []struct {
		name   string
		status int
		data   string
		n      int
		want   error
	}{
		{"empty", 200, "", 0, model.ErrNotCovered},
		{"ambiguous", 200, row + "," + row, 2, g.ErrKeyConflict},
		{"wrongVenue", 200, row + "," + strings.Replace(row, `"SZ"`, `"SH"`, 1), 1, model.ErrProtocol},
		{"wrongStock", 200, strings.Replace(row, "000001", "000002", 1), 0, model.ErrProtocol},
		{"early", 200, strings.Replace(row, "20240819", "20240816", 1), 0, model.ErrProtocol},
		{"forbidden", 403, "", 0, model.ErrUnauthorized},
		{"throttle", 429, "", 0, model.ErrRateLimited},
		{"expired", 0, "", 0, g.ErrCredentialExpired},
		{"truncated", 200, strings.Repeat(row+",", 5999) + row, 6000, g.ErrTruncated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := connectClient(t, qs.NorthboundHoldings, "northbound-holdings?symbol=000001.SZ&trade_date=20240819", tc.status, tc.data)
			bad := q
			bad.ID.Venue = "BJSE"
			bad.ID.Code = "920001"
			if g.Check(c, ep, selection, bad) == nil {
				t.Fatal("北交所越界")
			}
			r, err := g.Query(t.Context(), c, ep, selection, q)
			if !errors.Is(err, tc.want) || len(r.Records) != tc.n {
				t.Fatal(r.Completeness, len(r.Records), err)
			}
		})
	}
}

func TestConnectBeforeShenzhenOpened(t *testing.T) {
	const row = `{"trade_date":"20141117","hgt_ss":1,"hgt_sz":0,"ggt_sz":0}`
	c := connectClient(t, qs.ConnectFunds, "moneyflow-hsgt?trade_date=20141117", 200, row)
	r, e := g.Query(t.Context(), c, qs.ConnectFundsEndpoint(), selection, model.DateRange{Start: "2014-11-17", End: "2014-11-17"})
	if !errors.Is(e, flow.ErrConnectField) || len(r.Records) != 1 || r.Records[0].Value.ShenzhenNorth.Sign() != 0 || r.Records[0].Value.ShanghaiNorth.String() != "1" {
		t.Fatal("开通前原报须保留并标明制度缺口", e)
	}
}
