// 使用本机 HTTPS 测试服务演示按来源注入认证，不连接真实供应商。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const source = "example-feed"
const placeholder = "<application-token>"

type directory struct{ origin string }

func describe(id model.InstrumentID) (guanchao.Scope, error) {
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "instrument"}, id.Validate()
}

func (d directory) FetchPage(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[string], error) {
	if cursor != "" {
		return guanchao.Page[string]{}, model.ErrInvalidRequest
	}
	response, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{
		Method: http.MethodGet, URL: d.origin + "/name?code=" + url.QueryEscape(id.Code),
		RequireAuth: true, Repeatable: true,
	})
	if err != nil {
		return guanchao.Page[string]{}, err
	}
	var row struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(response.Body, &row); err != nil || row.Name == "" {
		return guanchao.Page[string]{}, model.ErrParse
	}
	return guanchao.Page[string]{Result: model.Result[string]{
		Completeness: model.Complete,
		Meta: model.Provenance{
			Source: source, Method: model.MethodOnline, Origin: model.OriginRaw,
			Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: id.Market},
		},
		Records: []model.Record[string]{{Value: row.Name}},
	}}, nil
}

func run() error {
	var attempts atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+placeholder {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, `{"name":"示例公司"}`)
	}))
	defer server.Close()

	// 只在首次受限请求时获取，真实应用由已授权的非交互式回调提供。
	tokens := guanchao.NewTokenSource(guanchao.AccessToken{}, func(ctx context.Context) (guanchao.AccessToken, error) {
		return guanchao.AccessToken{Value: placeholder, ExpiresAt: time.Now().Add(time.Hour)}, nil
	})
	defer tokens.Revoke()
	client := guanchao.NewClient(guanchao.WithHTTP(guanchao.HTTPConfig{
		Source: source, Origin: server.URL, Transport: server.Client().Transport,
		Policy: guanchao.HTTPPolicy{
			RequestTimeout: 3 * time.Second, AttemptTimeout: time.Second,
			MaxAttempts: 2, Backoff: 50 * time.Millisecond, MaxConcurrent: 1,
		},
		Credentials: func(ctx context.Context, request guanchao.HTTPRequest) (http.Header, error) {
			if request.Method != http.MethodGet || request.URL != server.URL+"/name?code=000001" {
				return nil, guanchao.ErrPermissionDenied
			}
			value, err := tokens.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"Authorization": {"Bearer " + value}}, nil
		},
		Diagnose: func(d guanchao.HTTPDiagnostic) {
			fmt.Println(d.Source, d.Stage, d.StatusCode)
			fmt.Println("发送次数", d.Attempts)
		},
	}))
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
	ep := guanchao.NewEndpoint[model.InstrumentID, string]("example.name", describe)
	scope, err := describe(id)
	if err != nil {
		return err
	}
	if err := guanchao.Register(client, ep, source, model.MethodOnline, []guanchao.Scope{scope}, directory{server.URL}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := guanchao.Query(ctx, client, ep, guanchao.Selection{Source: source, Method: model.MethodOnline}, id)
	if err != nil {
		return err
	}
	fmt.Println("记录数", len(result.Records))
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
