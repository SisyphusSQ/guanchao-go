package guanchao_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestJSONTokenAtDispatch(t *testing.T) {
	const origin = "https://account.example.invalid:6688"
	const value = secretMarker + "<\"&"
	const body = `{"product":"stock","id":9007199254740993}`
	req := gc.HTTPRequest{URL: origin + "/api", Method: http.MethodPost, ContentType: "application/json", Body: []byte(body), RequireAuth: true}
	var refresh, calls int
	token := gc.NewTokenSource(gc.AccessToken{}, func(ctx context.Context) (gc.AccessToken, error) {
		refresh++
		return gc.AccessToken{Value: value}, nil
	})
	cfg := gc.HTTPConfig{Source: "feed", Origin: origin, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		b, err := io.ReadAll(r.Body)
		var fields struct {
			Token   string
			ID      int64
			Product string
		}
		if err != nil || r.ContentLength != int64(len(b)) || json.Unmarshal(b, &fields) != nil || fields.Token != value || fields.ID != 9007199254740993 || fields.Product != "stock" || r.Header.Get("Authorization") != "" || r.URL.RawQuery != "" || r.GetBody != nil {
			t.Fatal("只允许单跳 JSON 令牌及原业务字段")
		}
		return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(value))}, nil
	}), Diagnose: func(d gc.HTTPDiagnostic) { assertRedacted(t, d) }}
	allow := func(q gc.HTTPRequest) bool {
		if q.URL != origin+"/api" || !bytes.Equal(q.Body, []byte(body)) {
			return false
		}
		q.Body[0] = 0
		return true
	}
	opt := gc.WithHTTPJSONToken(cfg, token, "token", allow)
	for _, invalid := range []string{`null`, `[]`, `{"toKen":""}`, `{"x":1,"x":2}`, `{"a":{"z":1,"Z":1}}`} {
		q := req
		q.Body = []byte(invalid)
		if _, err := runHTTP(t, q, opt); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
	}
	for _, change := range []func(*gc.HTTPRequest){
		func(r *gc.HTTPRequest) { r.Method = http.MethodGet },
		func(r *gc.HTTPRequest) { r.RequireAuth = false },
		func(r *gc.HTTPRequest) { r.ContentType = "text/plain" },
		func(r *gc.HTTPRequest) { r.URL = origin + "/other" },
		func(r *gc.HTTPRequest) { r.URL = "https://foreign.example.invalid/api" },
		func(r *gc.HTTPRequest) { r.Body = []byte(`{"product":"fund"}`) },
	} {
		q := req
		change(&q)
		if _, err := runHTTP(t, q, opt); err == nil {
			t.Fatal("不允许获取凭据")
		}
	}
	both := cfg
	both.Credentials = testCredentials
	if _, err := runHTTP(t, req, gc.WithHTTPJSONToken(both, token, "token", allow)); err == nil {
		t.Fatal("重复配置认证")
	}
	if refresh != 0 || calls != 0 {
		t.Fatal(refresh, calls)
	}
	r, err := runHTTP(t, req, opt)
	if !errors.Is(err, gc.ErrPermissionDenied) || refresh != 1 || calls != 1 || string(req.Body) != body {
		t.Fatal(err, refresh, calls)
	}
	assertRedacted(t, r)
	assertRedacted(t, err)
	assertRedacted(t, req)
	token.Revoke()
	if _, err := runHTTP(t, req, opt); !errors.Is(err, gc.ErrCredentialRevoked) || calls != 1 {
		t.Fatal(err, calls)
	}
}
