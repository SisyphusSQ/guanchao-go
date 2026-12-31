package lixinger_test

import (
	"encoding/json"
	"errors"
	"fmt"
	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

const key = "synthetic-lx-test-key"

var sel = gc.Selection{Source: lx.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
var ask = lx.Query{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "300750"}, Dates: model.DateRange{Start: "2025-01-01", End: "2025-02-01"}, Limit: 5}

const change = `{"date":"2025-01-01T16:00:00Z","declarationDate":"2025-01-13","capitalization":9007199254740993,"limitedSharesA":0,"outstandingSharesA":null,"capitalizationChangeRatio":-1.25e-3,"changeReason":"示例","other":11}`

func setup(t *testing.T, p lx.Product, status int, body string) (*gc.Client, *int) {
	t.Helper()
	sent := 0
	cfg := lx.Config{Products: []lx.Product{p}, Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Minute}}}
	cfg.Transport = transport(func(r *http.Request) (*http.Response, error) {
		sent++
		var req struct {
			Token, StockCode, StartDate, EndDate string
			StockCodes                           []string
			Limit                                int
		}
		if r.Method != "POST" || r.URL.String() != "https://open.lixinger.com/api/cn/company/"+string(p) || json.NewDecoder(r.Body).Decode(&req) != nil || req.Token != key {
			t.Fatal("产品或令牌不符")
		}
		if p == lx.UnlockOutlooks {
			if !slices.Equal(req.StockCodes, []string{ask.ID.Code}) || req.StartDate != "" || req.EndDate != "" || req.StockCode != "" {
				t.Fatal("解禁截面参数")
			}
		} else if req.StockCode != ask.ID.Code || req.StartDate != "2025-01-01" || req.EndDate != "2025-02-01" || req.Limit != 5 {
			t.Fatal("产品、令牌或查询范围不符")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	raw, _ := json.Marshal(cfg)
	if strings.Contains(fmt.Sprintf("%v %#v %s", cfg, cfg, raw), key) {
		t.Fatal("配置泄露")
	}
	c, err := lx.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &sent
}

func TestEquity(t *testing.T) {
	c, n := setup(t, lx.EquityChanges, 200, `{"code":1,"data":[`+change+`]}`)
	r, err := gc.Query(t.Context(), c, lx.EquityChangeEndpoint(), sel, ask)
	if err != nil || *n != 1 || len(r.Records) != 1 || r.Meta.Collected == nil || r.Meta.Source != lx.Source {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if v.Effective != "2025-01-02" || v.Announced != "2025-01-13" || v.Echoed || v.Total.Amount.Number.String() != "9007199254740993" || v.Total.ChangeRatio.String() != "-0.00125" || v.RestrictedA.Amount.Number.Sign() != 0 || v.CirculatingA.Amount.Missing != model.MissingEmpty || slices.Contains(v.Absent, "outstandingSharesA") || !slices.Contains(v.Absent, "outstandingSharesH") {
		t.Fatal(v)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestEquityPartial(t *testing.T) {
	c, n := setup(t, lx.EquityChanges, 200, `{"code":1,"data":[`+change+`,{"date":"2025-02-02","capitalization":8},{"date":"2025-01-03","stockCode":"000001","capitalization":10},{"date":"2025-01-05","capitalization":0.1},{"date":"2025-01-06","capitalization":"10"}]}`)
	r, err := gc.Query(t.Context(), c, lx.EquityChangeEndpoint(), sel, ask)
	if *n != 1 || !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrData) || r.Completeness != model.Partial || len(r.Records) != 1 || len(r.Failures) != 5 {
		t.Fatal(err, r)
	}
}

func TestDenials(t *testing.T) {
	for _, tc := range []struct {
		status int
		reply  string
		want   error
	}{
		{401, key, model.ErrUnauthorized}, {403, key, gc.ErrPermissionDenied}, {429, key, model.ErrRateLimited},
		{200, `{"code":1,"data":[]}`, model.ErrNotCovered},
		{200, `{"code":0,"message":"` + key + `","data":[]}`, model.ErrProtocol},
		{200, `{"code":1,"data":null}`, model.ErrProtocol},
		{200, `{"code":0,"code":1,"data":[]}`, model.ErrProtocol},
	} {
		c, n := setup(t, lx.EquityChanges, tc.status, tc.reply)
		_, err := gc.Query(t.Context(), c, lx.EquityChangeEndpoint(), sel, ask)
		if *n != 1 || !errors.Is(err, tc.want) || strings.Contains(fmt.Sprintf("%v %#v", err, err), key) {
			t.Fatal(tc.status, err)
		}
	}
}

func TestNoImplicitAccess(t *testing.T) {
	cfg := lx.Config{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("未经授权发出请求"); return nil, nil }), Products: []lx.Product{lx.EquityChanges}}
	if _, err := lx.NewClient(cfg); err == nil {
		t.Fatal("未填配额")
	}
	cfg.Windows = []gc.HTTPWindow{{Requests: 1, Period: time.Minute}}
	c, err := lx.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = gc.Query(t.Context(), c, lx.EquityChangeEndpoint(), sel, ask); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	q := ask
	q.Dates.End = "2035-01-02"
	if _, err = gc.Query(t.Context(), c, lx.EquityChangeEndpoint(), sel, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	q = ask
	q.ID.Venue = model.VenueXSHG
	if _, err = gc.Query(t.Context(), c, lx.EquityChangeEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestUnlockExpectation(t *testing.T) {
	for _, tc := range []struct {
		rows string
		want error
	}{
		{`{"stockCode":"300750","last_data_date":"2026-09-08","srl_last":100,"elr_s_y1":120,"srl_cap_r_last":0.021}`, nil},
		{`{"stockCode":"300750","elr_s_y1":0}`, nil},
		{`{"stockCode":"300750","srl_last":-3}`, model.ErrData},
		{`{"stockCode":"300750","srl_last":0.1}`, model.ErrData},
		{`{"stockCode":"000001","elr_s_y1":0}`, model.ErrData},
		{`{"stockCode":"300750","elr_s_y1":0},{"stockCode":"300750","elr_s_y1":0}`, model.ErrProtocol},
	} {
		c, n := setup(t, lx.UnlockOutlooks, 200, `{"code":1,"data":[`+tc.rows+`]}`)
		r, err := gc.Query(t.Context(), c, lx.UnlockOutlookEndpoint(), sel, ask.ID)
		if *n != 1 || !errors.Is(err, tc.want) {
			t.Fatal(err, r)
		}
		if err != nil {
			continue
		}
		if len(r.Records) != 1 || r.Meta.Precision != model.PrecisionUnknown || r.Meta.Coverage.Dates != nil {
			t.Fatal(r)
		}
		v := r.Records[0].Value
		if v.YearShares.Sign() == 0 {
			if v.NextShares != nil || v.Expected != "" {
				t.Fatal(v)
			}
		} else if v.Expected != "2026-09-08" || v.NextShares.String() != "100" || v.YearShares.String() != "120" || v.NextRatio.String() != "0.021" {
			t.Fatal(v)
		}
	}
}
