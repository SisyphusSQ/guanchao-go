package quantsonar_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(q *http.Request) (*http.Response, error) { return t(q) }

var requested = qs.DividendQuery{ConfirmedCNY: true, ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}, ExDate: "2024-06-21"}
var selection = gc.Selection{Source: qs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

const secret = "only-synthetic-credential"
const sample = `{"symbol":"600000.SH","end_date":"20231231","ann_date":"20240329","div_proc":"实施","stk_div":0.3,"stk_bo_rate":0,"stk_co_rate":0.3,"cash_div":1.23e-1,"cash_div_tax":null,"ex_date":"20240621","record_date":"20240620","pay_date":"20240621","div_listdate":"20240624","imp_ann_date":"20240613","extra":192}`

func setup(t *testing.T, status int, body string) (*gc.Client, *int) {
	t.Helper()
	sent := 0
	cfg := qs.Config{Products: []qs.Product{qs.Dividends}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil)}
	cfg.Transport = transport(func(r *http.Request) (*http.Response, error) {
		sent++
		if r.URL.Host != "quantsonar.com" || r.URL.Scheme != "https" || r.URL.Path != "/v1/shareholders/dividend" || r.Method != "GET" ||
			r.Header.Get("X-API-Key") != secret || strings.Contains(r.URL.String(), secret) || r.URL.Query().Get("symbol") != "600000.SH" || r.URL.Query().Get("ex_date") != "20240621" {
			t.Fatal("认证或路由不符")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	raw, _ := json.Marshal(cfg)
	if strings.Contains(fmt.Sprintf("%v %#v %s", cfg, cfg, raw), secret) {
		t.Fatal("配置泄露")
	}
	c, err := qs.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &sent
}

func TestDividend(t *testing.T) {
	c, n := setup(t, 200, "["+sample+"]")
	r, err := gc.Query(t.Context(), c, qs.DividendEndpoint(), selection, requested)
	if err != nil || *n != 1 || len(r.Records) != 1 || r.Meta.Collected == nil || r.Meta.Source != qs.Source || r.Meta.Coverage.Dates.Start != requested.ExDate {
		t.Fatal(err, r)
	}
	x := r.Records[0].Value
	if x.Cash.Number.String() != "0.123" || x.Cash.Currency != model.CurrencyCNY || x.Bonus.Number.Sign() != 0 || x.CashAfterTax.Missing != model.MissingEmpty || x.Capitalization.Number.String() != "0.3" || x.Proposal != "2024-03-29" || x.ImplementationNotice != "2024-06-13" || x.RecordDate != "2024-06-20" || x.PayDate != "2024-06-21" || x.ListingDate != "2024-06-24" || x.ExDate != requested.ExDate {
		t.Fatal(x)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestDividendPartial(t *testing.T) {
	absent := strings.Replace(sample, `"cash_div_tax":null,`, "", 1)
	c, _ := setup(t, 200, "["+strings.Join([]string{absent, strings.Replace(sample, ".SH", ".SZ", 1), strings.Replace(sample, "20240621", "20240624", 1), strings.Replace(sample, "1.23e-1", `"0.123"`, 1)}, ",")+"]")
	r, err := gc.Query(t.Context(), c, qs.DividendEndpoint(), selection, requested)
	if !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 3 {
		t.Fatal(err, r)
	}
	if a := r.Records[0].Value.Absent; len(a) != 1 || a[0] != "cash_div_tax" {
		t.Fatal(a)
	}
}

func TestDividendBoundary(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{200, "[]", model.ErrNotCovered}, {200, "null", model.ErrProtocol}, {200, `{"detail":"denied"}`, model.ErrProtocol},
		{401, secret, model.ErrUnauthorized}, {403, secret, gc.ErrPermissionDenied}, {422, secret, model.ErrInvalidRequest}, {429, secret, model.ErrRateLimited},
		{200, "[" + strings.Repeat(sample+",", 5999) + sample + "]", gc.ErrTruncated},
	} {
		c, n := setup(t, tc.status, tc.body)
		r, err := gc.Query(t.Context(), c, qs.DividendEndpoint(), selection, requested)
		if *n != 1 || !errors.Is(err, tc.want) || strings.Contains(fmt.Sprintf("%v %#v", err, err), secret) {
			t.Errorf("status %d want %v got %v", tc.status, tc.want, err)
		}
		if tc.want == gc.ErrTruncated && (len(r.Records) != 6000 || r.Completeness != model.Partial) {
			t.Error("截断项应保留")
		}
	}
}

func TestNoImplicitAccess(t *testing.T) {
	cfg := qs.Config{Transport: transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("未经授权不得发出请求")
		return nil, nil
	})}
	if _, err := qs.NewClient(cfg); err == nil {
		t.Fatal("未选择产品")
	}
	cfg.Products = []qs.Product{qs.Dividends}
	c, err := qs.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = gc.Query(context.Background(), c, qs.DividendEndpoint(), selection, requested)
	if !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	c, n := setup(t, 200, "[]")
	noUse := selection
	noUse.Use = ""
	if _, err := gc.Query(t.Context(), c, qs.DividendEndpoint(), noUse, requested); err == nil {
		t.Fatal("无用途")
	}
	missing := requested
	missing.ConfirmedCNY = false
	if _, err := gc.Query(t.Context(), c, qs.DividendEndpoint(), selection, missing); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	for _, code := range []string{"900900", "000001"} {
		wrong := requested
		wrong.ID.Code = code
		if _, err := gc.Query(t.Context(), c, qs.DividendEndpoint(), selection, wrong); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal(err)
		}
	}
	invalid := requested
	invalid.RecordDate = "2024-06-20"
	if _, err := gc.Query(t.Context(), c, qs.DividendEndpoint(), selection, invalid); !errors.Is(err, model.ErrInvalidRequest) || *n != 0 {
		t.Fatal(err, *n)
	}
}

func TestDividendRejectsAmbiguousFields(t *testing.T) {
	for _, bad := range []string{strings.Replace(sample, `"symbol"`, `"symbol":"600001.SH","symbol"`, 1), strings.Replace(sample, `"cash_div"`, `"cash_div":4.5,"cash_div"`, 1)} {
		c, _ := setup(t, 200, "["+sample+","+bad+"]")
		r, err := gc.Query(t.Context(), c, qs.DividendEndpoint(), selection, requested)
		if !errors.Is(err, model.ErrProtocol) || len(r.Records) != 1 || len(r.Failures) != 1 {
			t.Errorf("未区分冲突成员 %+v %v", r.Completeness, err)
		}
	}
}
