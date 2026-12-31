package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type secured struct{ address string }

func (d secured) FetchPage(ctx context.Context, id model.InstrumentID, cursor string) (gc.Page[string], error) {
	payload, err := json.Marshal(map[string]string{"product": "name", "code": id.Code})
	if err != nil {
		return gc.Page[string]{}, err
	}
	r, err := gc.DoHTTP(ctx, gc.HTTPRequest{Method: http.MethodPost, URL: d.address, Body: payload, ContentType: "application/json", RequireAuth: true})
	if err != nil {
		return gc.Page[string]{}, err
	}
	return gc.Page[string]{Result: model.Result[string]{Meta: model.Provenance{Source: source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: id.Market}}, Completeness: model.Complete, Records: []model.Record[string]{{Value: string(r.Body)}}}}, nil
}

// TestJSONToken 演示无外网的独立认证。只有表明产品的原始请求通过后才允许签发。
func TestJSONToken(t *testing.T) {
	var sent atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		var v struct{ Token, Product, Code string }
		if json.NewDecoder(r.Body).Decode(&v) != nil || v.Token != placeholder || v.Product != "name" || v.Code != "000001" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte("示例公司"))
	}))
	defer srv.Close()
	cfg := gc.HTTPConfig{Source: source, Origin: srv.URL, Transport: srv.Client().Transport}
	tokens := gc.NewTokenSource(gc.AccessToken{Value: placeholder}, nil)
	address := srv.URL + "/api"
	allow := func(r gc.HTTPRequest) bool {
		var request struct{ Product string }
		return r.URL == address && json.Unmarshal(r.Body, &request) == nil && request.Product == "name"
	}
	c := gc.NewClient(gc.WithHTTPJSONToken(cfg, tokens, "token", allow))
	ep := gc.NewEndpoint[model.InstrumentID, string]("example.secured", describe)
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
	scope, err := describe(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := gc.Register(c, ep, source, model.MethodOnline, []gc.Scope{scope}, secured{address}); err != nil {
		t.Fatal(err)
	}
	sel := gc.Selection{Source: source, Method: model.MethodOnline}
	result, err := gc.Query(t.Context(), c, ep, sel, id)
	if err != nil || len(result.Records) != 1 || result.Records[0].Value != "示例公司" {
		t.Fatal("受控产品未返回预期记录", err)
	}
	tokens.Revoke()
	if _, err := gc.Query(t.Context(), c, ep, sel, id); !errors.Is(err, gc.ErrCredentialRevoked) || sent.Load() != 1 {
		t.Fatal("撤销后必须拒绝", err)
	}
}
