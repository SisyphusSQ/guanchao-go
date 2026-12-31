package guanchao_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 保持父上下文的 Done 和 Err 正常，暂缓其对子上下文的取消通知。
// 多个并发取页共用父任务时，某一页可能已经释放名额，另一页还没收到通知。
type heldCancellation struct {
	context.Context
	parent  context.Context
	release <-chan struct{}
}

func (p heldCancellation) Done() <-chan struct{} { return p.parent.Done() }
func (p heldCancellation) Err() error            { return p.parent.Err() }
func (p heldCancellation) AfterFunc(f func()) func() bool {
	return context.AfterFunc(p.parent, func() {
		<-p.release
		f()
	})
}

// 排队等待结束时父任务已被取消，调用方通知尚未传播到取页子任务。
type cancelOnWake struct {
	*manualClock
	cancel context.CancelFunc
}

func (c cancelOnWake) Wait(ctx context.Context, delay time.Duration) error {
	if err := c.manualClock.Wait(ctx, delay); err != nil {
		return err
	}
	c.cancel()
	return nil
}

func TestHTTPDispatchCancellation(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		auth, duringSignature bool
		signed, sent          int
	}{
		{"before-signature", true, false, 1, 1},
		{"after-signature", true, true, 1, 0},
		{"public-retry", false, false, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			gate := make(chan struct{})
			defer close(gate)
			root := heldCancellation{Context: context.Background(), parent: parent, release: gate}
			signed, sent := 0, 0
			var summary guanchao.HTTPDiagnostic
			cfg := guanchao.HTTPConfig{
				Source: "feed", Origin: retryOrigin, Clock: cancelOnWake{newClock(), cancel},
				Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MaxAttempts: 2, Backoff: time.Second},
				Credentials: func(ctx context.Context, in guanchao.HTTPRequest) (http.Header, error) {
					signed++
					if tc.duringSignature {
						cancel()
					}
					return testCredentials(ctx, in)
				},
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					sent++
					if !tc.duringSignature && sent == 1 {
						return httpReply(503, ""), nil
					}
					return httpReply(200, ""), nil
				}),
				Diagnose: func(d guanchao.HTTPDiagnostic) { summary = d },
			}
			in := repeatableRead()
			in.RequireAuth = tc.auth
			_, err := runHTTPContext(t, root, in, guanchao.WithHTTP(cfg))
			if signed != tc.signed || sent != tc.sent || summary.Attempts != tc.sent ||
				summary.Kind != model.ErrCanceled || !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrCanceled) {
				t.Fatalf("父任务取消后签名 %d 次，发送 %d 次，诊断 %v，错误 %v", signed, sent, summary, err)
			}
			assertRedacted(t, err)
			assertRedacted(t, summary)
		})
	}
}

func TestHTTPDetachedDeadline(t *testing.T) {
	signed, sent := 0, 0
	var summary guanchao.HTTPDiagnostic
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin,
		Credentials: func(ctx context.Context, in guanchao.HTTPRequest) (http.Header, error) {
			signed++
			return testCredentials(ctx, in)
		},
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { sent++; return httpReply(200, ""), nil }),
		Diagnose:  func(d guanchao.HTTPDiagnostic) { summary = d },
	}
	client := guanchao.NewClient(guanchao.WithHTTP(cfg))
	sel := guanchao.Selection{Source: cfg.Source, Method: model.MethodOnline}
	registerRead(t, client, sel, func(ctx context.Context) error {
		detached := context.WithoutCancel(ctx)
		<-ctx.Done()
		in := repeatableRead()
		in.RequireAuth = true
		_, err := guanchao.DoHTTP(detached, in)
		return err
	})
	parent, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := guanchao.Query(parent, client, sampleDaily, sel, sampleRequest())
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, model.ErrTimeout) || errors.Is(err, context.Canceled) ||
		signed != 0 || sent != 0 || summary.Attempts != 0 || summary.Kind != model.ErrTimeout || summary.Exhausted != guanchao.HTTPTimeBudget {
		t.Fatalf("原始截止时间丢失，签名 %d 次，发送 %d 次，诊断 %v，错误 %v", signed, sent, summary, err)
	}
	assertRedacted(t, err)
	assertRedacted(t, summary)
}
