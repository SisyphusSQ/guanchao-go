package reliability_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func safe(t *testing.T, v any) {
	t.Helper()
	data, _ := json.Marshal(v)
	view := fmt.Sprintf("%v %#v %+v %s", v, v, v, data)
	if strings.Contains(view, marker) || strings.Contains(view, next) {
		t.Fatal("错误、回执或诊断中出现受控凭据或游标")
	}
}

func checkChain(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	safe(t, err)
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		for _, child := range e.Unwrap() {
			checkChain(t, child)
		}
	case interface{ Unwrap() error }:
		checkChain(t, e.Unwrap())
	}
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestHTTPRecovery(t *testing.T) {
	for _, tc := range []struct {
		name             string
		status, attempts int
		want             error
	}{
		{"reset", 0, 2, nil}, {"timeout", 0, 2, nil}, {"short", 200, 2, nil},
		{"busy", 503, 2, nil}, {"limit", 429, 2, nil}, {"exhausted", 503, 3, model.ErrProtocol},
		{"expired", 401, 1, model.ErrUnauthorized}, {"forbidden", 403, 1, gc.ErrPermissionDenied},
		{"invalid", 400, 1, model.ErrProtocol}, {"offline", 0, 1, model.ErrTransport},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent, signed := 0, 0
			var diagnostic gc.HTTPDiagnostic
			cfg := gc.HTTPConfig{
				Policy:      gc.HTTPPolicy{MaxAttempts: 3, Backoff: time.Millisecond, AttemptTimeout: 250 * time.Millisecond, RequestTimeout: 4 * time.Second},
				Diagnose:    func(d gc.HTTPDiagnostic) { diagnostic = d },
				Credentials: func(ctx context.Context, r gc.HTTPRequest) (http.Header, error) { signed++; return auth(ctx, r) },
				Transport: transport(func(r *http.Request) (*http.Response, error) {
					sent++
					if sent > 1 && tc.name != "exhausted" {
						return response(200, "restored"), nil
					}
					switch tc.name {
					case "timeout":
						<-r.Context().Done()
						return nil, r.Context().Err()
					case "reset":
						return nil, fmt.Errorf("%s: %w", marker, syscall.ECONNRESET)
					case "offline":
						return nil, errors.New(marker)
					case "short":
						r := response(200, marker)
						r.ContentLength = 123
						return r, nil
					}
					return response(tc.status, marker), nil
				}),
			}
			c := client(t, cfg)
			r, err := gc.Query(t.Context(), c, endpoint, selection, 1)
			checkChain(t, err)
			safe(t, diagnostic)
			if sent != tc.attempts || signed != sent || diagnostic.Attempts != sent || !errors.Is(err, tc.want) {
				t.Fatalf("发送=%d 签名=%d 诊断=%v 分类=%v", sent, signed, diagnostic, model.ErrorKinds(err))
			}
			if tc.want == nil && (len(r.Records) != 1 || r.Records[0].Value != "restored") {
				t.Fatal("丢失恢复响应")
			}
			if tc.want != nil && len(r.Records) != 0 {
				t.Fatal("交付失败正文")
			}
			if tc.name == "exhausted" && diagnostic.Exhausted != gc.HTTPAttemptBudget {
				t.Fatal(diagnostic)
			}
			t.Logf("尝试=%d 结果=%v", sent, model.ErrorKinds(err))
		})
	}
}

func TestTokenExpiryAndRevocation(t *testing.T) {
	refreshed, sent := 0, 0
	tokens := gc.NewTokenSource(gc.AccessToken{Value: "unused", ExpiresAt: time.Now().Add(-time.Minute)}, func(context.Context) (gc.AccessToken, error) {
		refreshed++
		return gc.AccessToken{Value: marker}, nil
	})
	cfg := gc.HTTPConfig{Policy: gc.HTTPPolicy{MaxAttempts: 3},
		Credentials: func(ctx context.Context, _ gc.HTTPRequest) (http.Header, error) {
			key, err := tokens.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"Authorization": {"Bearer " + key}}, nil
		},
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "Bearer "+marker {
				t.Fatal("未刷新")
			}
			sent++
			return response(200, "ok"), nil
		}),
	}
	c := client(t, cfg)
	if err := query(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	tokens.Revoke()
	err := query(t.Context(), c)
	checkChain(t, err)
	if !errors.Is(err, gc.ErrCredentialRevoked) || sent != 1 || refreshed != 1 {
		t.Fatal(err, sent, refreshed)
	}
	t.Log("过期后刷新一次，撤权后无发送")
}

func TestSeparateSourceCheckpoints(t *testing.T) {
	first, switches := 0, 0
	c := client(t, gc.HTTPConfig{Transport: transport(func(r *http.Request) (*http.Response, error) {
		first++
		if r.URL.Path == "/second" {
			return response(403, marker), nil
		}
		return response(200, "before"), nil
	})})
	consume := func(model.Result[string], gc.Checkpoint) error { return nil }
	a, err := gc.Stream(t.Context(), c, endpoint, selection, 2, plan, gc.Checkpoint{}, consume)
	checkChain(t, err)
	safe(t, a.Checkpoint)
	if !errors.Is(err, gc.ErrPermissionDenied) || first != 2 || a.Checkpoint.Progress().Pages != 1 {
		t.Fatal(err, first, a.Checkpoint)
	}
	// 另一个已独立获权的来源，只能由应用明确重新查询。
	s := selection
	s.Source = "alternate"
	d := client(t, gc.HTTPConfig{Source: s.Source, Transport: transport(func(r *http.Request) (*http.Response, error) {
		switches++
		return response(200, r.URL.Path), nil
	})})
	_, err = gc.Stream(t.Context(), d, endpoint, s, 2, plan, a.Checkpoint, consume)
	if !errors.Is(err, gc.ErrCursor) || switches != 0 {
		t.Fatal(err, switches)
	}
	b, err := gc.Stream(t.Context(), d, endpoint, s, 2, plan, gc.Checkpoint{}, consume)
	if err != nil || switches != 2 || !b.Checkpoint.Progress().Done {
		t.Fatal(err, switches, b.Checkpoint)
	}
	t.Log("拒权停止，跨源旧续点派发 0 次，新查询独立读取两页")
}

// 第二页收到拒权，后续请求没有签发。恢复原权限后只续读失败页，未派发项另查。
func TestBatchResumesAfterPermissionRestored(t *testing.T) {
	var sent []string
	allowed := false
	c := client(t, gc.HTTPConfig{Transport: transport(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.URL.Path)
		if !allowed && r.URL.Path == "/second" {
			return response(http.StatusForbidden, marker), nil
		}
		return response(http.StatusOK, r.URL.Path), nil
	})})
	items, err := gc.QueryBatch(t.Context(), c, endpoint, selection, []int{2, 1}, plan)
	checkChain(t, err)
	if !errors.Is(err, gc.ErrPermissionDenied) || !errors.Is(err, model.ErrPartial) ||
		len(items) != 2 || len(sent) != 2 || len(items[0].Result.Records) != 1 ||
		items[0].Checkpoint.Progress().Pages != 1 || !errors.Is(items[1].Err, gc.ErrBatchStopped) {
		t.Fatal("拒权后未能保存已确认页或停止后续请求", err, sent)
	}

	allowed = true
	var resumed []string
	out, err := gc.Stream(t.Context(), c, endpoint, selection, items[0].Request, plan, items[0].Checkpoint,
		func(p model.Result[string], _ gc.Checkpoint) error {
			for _, row := range p.Records {
				resumed = append(resumed, row.Value)
			}
			return nil
		})
	if err != nil || !out.Checkpoint.Progress().Done || len(resumed) != 1 || resumed[0] != "/second" {
		t.Fatal("未从原边界恢复", err, resumed)
	}
	pending, err := gc.QueryBatch(t.Context(), c, endpoint, selection, []int{items[1].Request}, plan)
	if err != nil || len(pending) != 1 || !pending[0].Checkpoint.Progress().Done ||
		strings.Join(sent, ",") != "/first,/second,/second,/first" {
		t.Fatal("未派发项应从头读取", err, sent)
	}
}
