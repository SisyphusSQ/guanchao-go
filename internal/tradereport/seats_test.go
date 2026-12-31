package tradereport_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/asharehub"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

var day = flow.TradingDayQuery{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}, Day: "2025-01-03", ConfirmedCNY: true}

type inspect func(*http.Request) (*http.Response, error)

func (f inspect) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fixture(t *testing.T, source, product string, status int, body string) (*guanchao.Client, guanchao.Selection) {
	t.Helper()
	rec := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: body})
	t.Cleanup(func() {
		if len(rec.Calls()) != 1 {
			t.Errorf("实际发送 %d 次", len(rec.Calls()))
		}
	})
	head := "https://asharehub.com/v2/market/"
	if source == quantsonar.Source {
		head = "https://quantsonar.com/v1/market/"
	}
	token := guanchao.NewTokenSource(guanchao.AccessToken{Value: "fixture"}, nil)
	tr := inspect(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.String() != head+product+"?symbol=000001.SZ&trade_date=20250103" || req.Header.Get("X-API-Key") != "fixture" {
			t.Fatal("请求超出单券单日产品范围")
		}
		return rec.RoundTrip(req)
	})
	env := guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled)
	var c *guanchao.Client
	var err error
	if source == asharehub.Source {
		c, err = asharehub.NewClient(asharehub.Config{Products: []asharehub.Product{asharehub.Product(product)}, Token: token, Transport: tr}, env)
	} else {
		c, err = quantsonar.NewClient(quantsonar.Config{Products: []quantsonar.Product{quantsonar.Product(product)}, Token: token, Transport: tr}, env)
	}
	if err != nil {
		t.Fatal(err)
	}
	return c, guanchao.Selection{Source: source, Method: model.MethodOnline, Use: admission.PersonalResearch}
}

func TestListingDefinition(t *testing.T) {
	body := `[{"symbol":"000001.SZ","trade_date":"20250103","amount":30000,"l_buy":80,"l_sell":20,"l_amount":100}]`
	for _, source := range []string{asharehub.Source, quantsonar.Source} {
		c, s := fixture(t, source, "top-list", 200, body)
		if err := guanchao.Check(c, flow.ReportedSeatEndpoint(), s, day); err == nil {
			t.Fatal("统计权限不能读取席位")
		}
		r, err := guanchao.Query(t.Context(), c, flow.ReportedListingEndpoint(), s, day)
		if !errors.Is(err, flow.ErrBoardCoverage) || len(r.Records) != 1 || r.Meta.Collected == nil {
			t.Fatal(err, r)
		}
		v := r.Records[0].Value
		if source == asharehub.Source {
			if v.Computed.String() != "100" || errors.Is(err, flow.ErrBoardConflict) {
				t.Fatal(err, v)
			}
		} else if v.Computed.String() != "60" || !errors.Is(err, flow.ErrBoardConflict) {
			t.Fatal(err, v)
		}
		if v.LAmount.Number.String() != "100" || v.Buy.Currency != model.CurrencyCNY || v.Reason != "" {
			t.Fatal(v)
		}
	}
}

const seat = `{"symbol":"000001.SZ","trade_date":"20250103","exalter":"机构专用","side":0,"reason":"甲","buy":12,"sell":20,"net_buy":-8,"buy_rate":0.2}`

func TestSeatSource(t *testing.T) {
	body := "[" + strings.Join([]string{seat, strings.Replace(seat, `"side":0`, `"side":"1"`, 1), strings.Replace(seat, `"甲"`, `"乙"`, 1), strings.Replace(seat, "000001.SZ", "600000.SH", 1), strings.Replace(seat, "20250103", "20250102", 1)}, ",") + "]"
	for _, source := range []string{asharehub.Source, quantsonar.Source} {
		c, s := fixture(t, source, "top-inst", 200, body)
		r, err := guanchao.Query(t.Context(), c, flow.ReportedSeatEndpoint(), s, day)
		if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrProtocol) || len(r.Records) != 3 {
			t.Fatal(err, r)
		}
		a, b, d := r.Records[0].Value, r.Records[1].Value, r.Records[2].Value
		if a.Net.String() != "-8" || a.Amounts.ReportedNet.Number.String() != "-8" || b.SideCode != "1" || d.Reason != "乙" || d.Row != 3 {
			t.Fatal(a, b, d)
		}
		if source == asharehub.Source {
			if a.Side != flow.BuySide || b.Side != flow.SellSide || a.Kind != flow.Institution || !a.PercentRates {
				t.Fatal(a, b)
			}
		} else if a.Side != "" || a.Kind != flow.SeatUnknown || a.PercentRates {
			t.Fatal(a)
		}
	}
}

func TestSeatRefusal(t *testing.T) {
	for _, tc := range []struct {
		status int
		raw    string
		want   error
		n      int
	}{
		{403, "", model.ErrUnauthorized, 0}, {429, "", model.ErrRateLimited, 0},
		{200, "[]", model.ErrNotCovered, 0},
		{200, "[" + strings.Replace(seat, "-8", "-9", 1) + "]", flow.ErrBoardConflict, 1},
		{200, "[" + strings.Replace(seat, "12", "null", 1) + "]", flow.ErrBoardCoverage, 1},
	} {
		c, s := fixture(t, asharehub.Source, "top-inst", tc.status, tc.raw)
		r, err := guanchao.Query(t.Context(), c, flow.ReportedSeatEndpoint(), s, day)
		if !errors.Is(err, tc.want) || len(r.Records) != tc.n {
			t.Fatal(tc, r, err)
		}
		if tc.n == 1 && tc.want == flow.ErrBoardCoverage && r.Records[0].Value.Net != nil {
			t.Fatal("用实报净额补造缺买入")
		}
	}
}

func TestNegativeReportedTotal(t *testing.T) {
	body := `[{"symbol":"000001.SZ","trade_date":"20250103","l_buy":10,"l_sell":20,"l_amount":-10},{"symbol":"000001.SZ","trade_date":"20250103","l_amount":-1}]`
	c, s := fixture(t, asharehub.Source, "top-list", 200, body)
	r, err := guanchao.Query(t.Context(), c, flow.ReportedListingEndpoint(), s, day)
	if !errors.Is(err, flow.ErrBoardConflict) || len(r.Records) != 2 || r.Records[0].Value.LAmount.Number.String() != "-10" || r.Records[0].Value.Computed.String() != "30" || r.Records[1].Value.Computed != nil {
		t.Fatal(err, r)
	}
}
