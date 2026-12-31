package rqwire

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestOnlySelectedMethodReceivesCredentials(t *testing.T) {
	const raw = `{"method":"get_status_change_reason","order_book_ids":["000004.XSHE"],"market":"cn","start_date":"2026-06-01","end_date":"2026-07-31"}`
	req := gc.HTTPRequest{URL: Origin + "/api", Method: http.MethodPost, ContentType: "application/json", Body: []byte(raw), RequireAuth: true}
	gate := New(Status, gc.AccessToken{Value: "held", ExpiresAt: time.Now().Add(time.Minute)}, nil)
	headers, err := gate.Credentials(t.Context(), req)
	if err != nil || headers.Get(privateHeader) != "held" {
		t.Fatal("有效目标未获得凭据")
	}
	for _, change := range []func(*gc.HTTPRequest){
		func(r *gc.HTTPRequest) { r.URL = Origin + "/auth" },
		func(r *gc.HTTPRequest) { r.URL = Origin + ".invalid/api" },
		func(r *gc.HTTPRequest) { r.ContentType = "text/plain" },
		func(r *gc.HTTPRequest) { r.Method = http.MethodGet },
		func(r *gc.HTTPRequest) { r.RequireAuth = false },
		func(r *gc.HTTPRequest) { r.Repeatable = true },
		func(r *gc.HTTPRequest) {
			r.Body = []byte(strings.Replace(raw, Status, "get_special_treatment_info", 1))
		},
		func(r *gc.HTTPRequest) {
			r.Body = []byte(strings.Replace(raw, `"000004.XSHE"`, `"000004.XSHE","600000.XSHG"`, 1))
		},
		func(r *gc.HTTPRequest) { r.Body = []byte(strings.Replace(raw, "XSHE", "XSHG", 1)) },
		func(r *gc.HTTPRequest) {
			r.Body = []byte(strings.Replace(raw, `"market"`, `"market":"hk","market"`, 1))
		},
		func(r *gc.HTTPRequest) { r.Body = []byte(strings.Replace(raw, "}", `,"token":"stale"}`, 1)) },
	} {
		altered := req
		change(&altered)
		if h, e := gate.Credentials(t.Context(), altered); len(h) != 0 || !errors.Is(e, model.ErrUnauthorized) {
			t.Fatal("越界调用取得凭据")
		}
	}
	for _, url := range []string{Origin + "/auth", Origin + ".invalid/api", Origin + "/api?extra=1"} {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(req.Body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header = headers.Clone()
		r.Header.Set("Content-Type", "application/json")
		if _, err = gate.RoundTrip(r); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatal(err)
		}
	}
}

func TestWarningMethodDoesNotAcceptDateFilters(t *testing.T) {
	gate := New(Warnings, gc.AccessToken{Value: "held", ExpiresAt: time.Now().Add(time.Minute)}, nil)
	for _, method := range []string{Warnings, Status} {
		req := gc.HTTPRequest{URL: Origin + "/api", Method: http.MethodPost, ContentType: "application/json", RequireAuth: true,
			Body: []byte(`{"method":"` + method + `","order_book_ids":["000020.XSHE"],"market":"cn","start_date":"2025-01-01","end_date":"2025-02-01"}`)}
		if h, err := gate.Credentials(t.Context(), req); len(h) != 0 || !errors.Is(err, model.ErrUnauthorized) {
			t.Fatal("不能按日期过滤或切换产品")
		}
	}
}

func TestFixingsRequireSpotAndOneQuotedDirection(t *testing.T) {
	const raw = `{"method":"econ.get_cny_reference_rate","start_date":"2025-01-02","end_date":"2025-01-03","fields":"100JPY/CNY","tenor":"spot"}`
	g := New(Fixings, gc.AccessToken{Value: "held", ExpiresAt: time.Now().Add(time.Minute)}, nil)
	r := gc.HTTPRequest{URL: Origin + "/api", Method: http.MethodPost, ContentType: "application/json", Body: []byte(raw), RequireAuth: true}
	if _, err := g.Credentials(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		strings.Replace(raw, "spot", "forward_3m", 1),
		strings.Replace(raw, "100JPY/CNY", "JPY/CNY", 1),
		strings.Replace(raw, "100JPY/CNY", "100JPY/CNY,USD/CNY", 1),
		strings.Replace(raw, "2025-01-03", "2025-01-01", 1),
		strings.Replace(raw, `"start_date"`, `"order_book_ids":["600000.XSHG"],"start_date"`, 1),
		strings.Replace(raw, `"start_date"`, `"market":"cn","start_date"`, 1),
		strings.Replace(raw, Fixings, Status, 1),
	} {
		r.Body = []byte(body)
		if h, err := g.Credentials(t.Context(), r); !errors.Is(err, model.ErrUnauthorized) || len(h) != 0 {
			t.Fatal("越界参数取得凭据")
		}
	}
}
