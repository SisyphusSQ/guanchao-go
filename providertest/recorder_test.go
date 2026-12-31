package providertest_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
)

func TestRecorder(t *testing.T) {
	start := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	header := http.Header{"Retry-After": {"7"}}
	r := providertest.NewRecorder(start, providertest.Reply{Status: 429, Header: header}, providertest.Reply{Status: 200})
	header.Set("Retry-After", "0")
	req, err := http.NewRequest(http.MethodGet, "https://example.invalid/private-marker", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "private-marker")
	resp, err := r.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "7" {
		t.Fatal("回复发生改变")
	}
	if err := r.Wait(req.Context(), 7*time.Second); err != nil {
		t.Fatal(err)
	}
	resp, err = r.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	calls := r.Calls()
	if resp.StatusCode != 200 || len(calls) != 2 || calls[0].At != start || calls[1].At != start.Add(7*time.Second) || calls[1].Method != http.MethodGet || strings.Contains(fmt.Sprintf("%#v", calls), "private-marker") {
		t.Fatal("请检查调用顺序、时间与信息隔离")
	}
	calls[0].Method = "modified"
	if r.Calls()[0].Method != http.MethodGet {
		t.Fatal("外部改写了已记录的调用")
	}
	if _, err := r.RoundTrip(req); !errors.Is(err, providertest.ErrUnexpectedCall) {
		t.Fatal("未识别额外请求")
	}
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	if !errors.Is(r.Wait(ctx, time.Hour), context.Canceled) || r.Now() != calls[1].At {
		t.Fatal("取消后仍在等待")
	}
}

func TestSkippedAndOutOfScope(t *testing.T) {
	ctx := context.Background()
	var s providertest.Suite[string, string]
	if !errors.Is(s.Run(ctx), providertest.ErrNotRun) {
		t.Fatal("缺少用例")
	}
	s.Setup = func(*providertest.Recorder) (*guanchao.Client, error) { return guanchao.NewClient(), nil }
	s.Selection = guanchao.Selection{Source: "test-source", Method: model.MethodOnline}
	s.Endpoint = guanchao.NewEndpoint[string, string]("test.close", func(string) (guanchao.Scope, error) { return guanchao.Scope{Market: "CN", Granularity: "day"}, nil })
	if _, err := s.RunLive(ctx, guanchao.NewClient(), ""); !errors.Is(err, providertest.ErrNotRun) || !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("未声明的能力 %v", err)
	}
	c := providertest.Case[string, string]{Name: "unregistered", WantState: model.Complete}
	var problem *providertest.Violation
	if err := s.Run(ctx, c); !errors.As(err, &problem) || problem.Stage != "capability" {
		t.Fatalf("能力检查 %v", err)
	}
	s.Setup = func(*providertest.Recorder) (*guanchao.Client, error) { return nil, errors.New("private-marker") }
	if err := s.Run(ctx, c); !errors.As(err, &problem) || problem.Stage != "setup" || strings.Contains(err.Error(), "private-marker") {
		t.Fatal("注册错误不应暴露原文")
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Run(stopped, c); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
