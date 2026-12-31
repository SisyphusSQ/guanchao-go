package sparkdata_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sparkdata"
)

var marginsSelection = gc.Selection{Source: sparkdata.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func marginsClient(t *testing.T, op string, status int, body string) *gc.Client {
	t.Helper()
	calls := 0
	cfg := sparkdata.Config{Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Minute}},
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			calls++
			want := "https://spark-data.cn/v1/data/operations/" + op
			if calls > 1 || r.Method != "POST" || r.URL.String() != want || r.Header.Get("Authorization") != "Bearer "+key {
				t.Fatal("路由或权限不符")
			}
			var req struct {
				Parameters struct {
					BeginDate, EndDate          string
					PageNo, PageSize            any
					StockObject, SecuMarketCode []string
				}
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil {
				t.Fatal("参数")
			}
			p := req.Parameters
			if p.BeginDate != "2025-09-19" || p.EndDate != p.BeginDate {
				t.Fatal("日期")
			}
			if op == "StockSecuritiesMargin" {
				if p.PageNo != float64(1) || p.PageSize != float64(5) || len(p.StockObject) != 1 || p.StockObject[0] != "600000.SH" || p.SecuMarketCode != nil {
					t.Fatal(p)
				}
			} else if p.PageNo != "1" || p.PageSize != "5" || len(p.SecuMarketCode) != 1 || p.SecuMarketCode[0] != "demo-1" || p.StockObject != nil {
				t.Fatal(p)
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
	makeClient := sparkdata.NewMarginMarketClient
	if op == "StockSecuritiesMargin" {
		makeClient = sparkdata.NewMarginDetailClient
	}
	c, err := makeClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSingleVenueMargin(t *testing.T) {
	q := sparkdata.MarginMarketQuery{Venue: model.VenueXSHG, Day: "2025-09-19", MarketCode: "demo-1", ReportedName: "沪市"}
	const row = `{"secumarketcode":"沪市","enddate":"2025-09-19","financebalance":"9007199254740993.00","financebuyvalue":"0","securitylendingmargin":"3","securitylendingbalance":null}`
	get := func(status int, rows string) (model.Result[sparkdata.MarginMarket], error) {
		body := `{"meta":{"contract":{"currency":"CNY","units":"per_operation_schema"}},"data":{"operation":"MarginTradeStats","rows":[` + rows + `]}}`
		c := marginsClient(t, "MarginTradeStats", status, body)
		return gc.Query(t.Context(), c, sparkdata.MarginMarketEndpoint(), marginsSelection, q)
	}
	r, err := get(200, row)
	if !errors.Is(err, flow.ErrMarginCoverage) || len(r.Records) != 1 || r.Meta.Collected == nil {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if _, ok := v.Fields[flow.LendingBalance]; !ok || v.Fields[flow.LendingBalance] != nil || v.Fields[flow.FinancingBalance].String() != "9007199254740993.00" || v.Fields[flow.FinancingBought].Sign() != 0 || v.Units != "per_operation_schema" || v.Currency != "CNY" || v.OriginalCode != "沪市" {
		t.Fatal(v)
	}
	if _, ok := v.Fields[flow.LendingRepaid]; ok {
		t.Fatal("未提供的偿还量")
	}
	for _, tc := range []struct {
		status int
		rows   string
		want   error
		keep   int
	}{
		{200, "", model.ErrNotCovered, 0}, {200, row + "," + strings.Replace(row, "沪市", "深市", 1), model.ErrProtocol, 1},
		{200, strings.Replace(row, "09-19", "09-20", 1), model.ErrProtocol, 0}, {200, strings.Repeat(row+",", 5) + row, gc.ErrTruncated, 5},
		{200, row + "," + row, gc.ErrKeyConflict, 2}, {401, row, model.ErrUnauthorized, 0}, {429, row, model.ErrRateLimited, 0},
	} {
		got, err := get(tc.status, tc.rows)
		if !errors.Is(err, tc.want) || len(got.Records) != tc.keep {
			t.Fatal(err, got)
		}
	}
}

func TestMarginMarketIdentity(t *testing.T) {
	c := marginsClient(t, "MarginTradeStats", 200, "")
	q := sparkdata.MarginMarketQuery{Venue: model.VenueXSHG, Day: "2025-09-19", ReportedName: "沪市"}
	for _, code := range []string{"ALL", "深市", "沪深两市", "京市"} {
		q.MarketCode = code
		if err := gc.Check(c, sparkdata.MarginMarketEndpoint(), marginsSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatalf("market %s: %v", code, err)
		}
	}
	q.Venue, q.MarketCode, q.ReportedName = "", "沪市", "沪深京市"
	if err := gc.Check(c, sparkdata.MarginMarketEndpoint(), marginsSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	q.MarketCode = "ALL"
	if err := gc.Check(c, sparkdata.MarginMarketEndpoint(), marginsSelection, q); err != nil {
		t.Fatal(err)
	}
}

func TestStockMarginAndPermissions(t *testing.T) {
	const body = `{"meta":{"contract":{"currency":"CNY","units":{"securityvolume":"股"}}},"data":{"operation":"StockSecuritiesMargin","rows":[
 {"stockcode":"600000","tradingday":"2025-09-19","securityvolume":"250","securityvalue":"530.4","financerefundvalue":"-1","financevalue":"0","securityrefundvolume":""}]}}`
	q := flow.TradingDayQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetStock, Code: "600000"}, Day: "2025-09-19", ConfirmedCNY: true}
	get := func(b string) (model.Result[flow.ReportedMargin], error) {
		c := marginsClient(t, "StockSecuritiesMargin", 200, b)
		if err := gc.Check(c, sparkdata.IssuanceEndpoint(), marginsSelection, sparkdata.IssuanceQuery{ID: q.ID, Page: 1, Size: 1}); err == nil {
			t.Fatal("跨产品授权")
		}
		return gc.Query(t.Context(), c, flow.ReportedMarginEndpoint(), marginsSelection, q)
	}
	r, err := get(body)
	if !errors.Is(err, flow.ErrMarginCoverage) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	f := r.Records[0].Value.Fields
	if f[flow.FinancingRepaid].Number.String() != "-1" || f[flow.FinancingBalance].Number.Sign() != 0 || f[flow.LendingRemaining].Unit != model.UnitShare ||
		f[flow.LendingBalance].Number.String() != "530.4" || f[flow.LendingRepaid].Missing != model.MissingEmpty {
		t.Fatal(f)
	}
	for _, tc := range []struct {
		from, to string
		want     error
	}{
		{"股", "万股", model.ErrUnitMismatch}, {"CNY", "USD", model.ErrInvalidCurrency}, {"600000", "600001", model.ErrProtocol}, {"StockSecuritiesMargin", "MarginTradeStats", model.ErrProtocol},
	} {
		result, err := get(strings.Replace(body, tc.from, tc.to, 1))
		if !errors.Is(err, tc.want) || len(result.Records) != 0 {
			t.Fatal(err, result)
		}
	}
}
