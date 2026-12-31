package ricequant_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	rq "github.com/SisyphusSQ/guanchao-go/v2/ricequant"
)

type localTransport func(*http.Request) (*http.Response, error)

func (f localTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const secret = "temporary-test-value"

var selection = gc.Selection{Source: rq.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
var query = rq.StatusQuery{ID: model.InstrumentID{Market: "CN", Asset: "stock", Venue: "XSHE", Code: "000004"}, Dates: model.DateRange{Start: "2026-06-01", End: "2026-07-31"}}

const args = `{"method":"get_status_change_reason","order_book_ids":["000004.XSHE"],"market":"cn","start_date":"2026-06-01","end_date":"2026-07-31"}`
const columns = "change_reason,order_book_id,change_date,change_type\n"
const statusRow = "\"甲,乙\",000004.XSHE,2026-06-23,退市整理期\n"

func settings(t *testing.T, product rq.Product, expected string, status int, content string, trips *int) rq.Config {
	t.Helper()
	tr := localTransport(func(r *http.Request) (*http.Response, error) {
		(*trips)++
		if r.URL.String() != "https://rqdata.ricequant.com/api" || r.Method != "POST" || len(r.Header) != 2 || r.Header.Get("Token") != secret || r.Header.Get("Content-Type") != "application/json" {
			t.Fatal("不应发送凭据或多余头")
		}
		var sent, want map[string]any
		if json.NewDecoder(r.Body).Decode(&sent) != nil || json.Unmarshal([]byte(expected), &want) != nil || !reflect.DeepEqual(sent, want) {
			t.Fatal("请求范围不符")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/csv; charset=utf-8"}, "Location": {"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader(content))}, nil
	})
	return rq.Config{Product: product, Token: gc.AccessToken{Value: secret, ExpiresAt: time.Now().Add(time.Hour)}, Windows: []gc.HTTPWindow{{Requests: 3, Period: time.Minute}}, MaxResponseBytes: 1 << 16, Transport: tr}
}

func TestStatusCSV(t *testing.T) {
	var trips int
	cfg := settings(t, rq.StatusChanges, args, 200, "\ufeff"+columns+statusRow+
		",000004.XSHE,2026-07-14,终止上市\n"+
		"甲,000004.XSHG,2026-07-14,摘牌\n"+
		"乙,000004.XSHE,2026-08-01,摘牌\n"+
		"\"截断", &trips)
	c, err := rq.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	r, err := gc.Query(t.Context(), c, rq.StatusEndpoint(), selection, query)
	for _, w := range []error{model.ErrInvalidInstrumentID, model.ErrInvalidTime, rq.ErrHistory, model.ErrParse, gc.ErrTruncated} {
		if !errors.Is(err, w) {
			t.Fatal(err, w)
		}
	}
	if trips != 1 || len(r.Records) != 2 || r.Completeness != model.Partial || r.Meta.Collected == nil || r.Records[0].Meta.Coverage.Dates.Start != "2026-06-23" || r.Records[0].Value.Reason != "甲,乙" || r.Records[1].Value.Reason != "" || r.Records[1].Value.Type != "终止上市" {
		t.Fatal(r)
	}
}

func TestStatusScopeAndExpiry(t *testing.T) {
	var trips int
	cfg := settings(t, rq.StatusChanges, args, 200, columns+statusRow, &trips)
	for _, token := range []gc.AccessToken{{}, {Value: secret}, {Value: secret, ExpiresAt: time.Now().Add(-time.Second)}, {Value: secret, ExpiresAt: time.Now().Add(3 * time.Hour)}} {
		cfg.Token = token
		c, err := rq.NewClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = gc.Query(t.Context(), c, rq.StatusEndpoint(), selection, query); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatal(err)
		}
		q := query
		q.ID.Venue, q.ID.Code = "BJSE", "920001"
		if err := gc.Check(c, rq.StatusEndpoint(), selection, q); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal(err)
		}
	}
	if trips != 0 {
		t.Fatal(trips)
	}
}

func TestStatusStops(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{401, "hidden upstream", model.ErrUnauthorized}, {403, "hidden upstream", model.ErrUnauthorized}, {429, "hidden upstream", model.ErrRateLimited},
		{302, "hidden upstream", model.ErrProtocol}, {200, "hidden upstream", model.ErrProtocol}, {200, columns, model.ErrNotCovered},
		{200, strings.Replace(columns, "order_book_id", "change_date", 1), model.ErrProtocol},
	} {
		var trips int
		cfg := settings(t, rq.StatusChanges, args, tc.code, tc.body, &trips)
		var diag gc.HTTPDiagnostic
		cfg.Diagnose = func(d gc.HTTPDiagnostic) { diag = d }
		c, err := rq.NewClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		_, err = gc.Query(t.Context(), c, rq.StatusEndpoint(), selection, query)
		if !errors.Is(err, tc.want) {
			t.Fatal(err, tc.want)
		}
		public := fmt.Sprintf("%v %#v %v %#v", err, cfg, diag, cfg.Token)
		if strings.Contains(public, "hidden upstream") || strings.Contains(public, secret) {
			t.Fatal("泄漏凭据或原文")
		}
		if tc.code == 401 || tc.code == 403 {
			if _, err = gc.Query(t.Context(), c, rq.StatusEndpoint(), selection, query); !errors.Is(err, model.ErrUnauthorized) {
				t.Fatal(err)
			}
		}
		if trips != 1 {
			t.Fatal(trips)
		}
	}
}
