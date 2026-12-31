package reliability_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type body struct {
	io.ReadCloser
	read    sync.Once
	entered chan<- struct{}
	closed  *atomic.Int64
}

func (b *body) Read(p []byte) (int, error) {
	b.read.Do(func() { b.entered <- struct{}{} })
	return b.ReadCloser.Read(p)
}
func (b *body) Close() error { b.closed.Add(1); return b.ReadCloser.Close() }

func waitFor(t *testing.T, ready func() bool) {
	t.Helper()
	end := time.Now().Add(5 * time.Second)
	for !ready() {
		if time.Now().After(end) {
			t.Fatal("未在窗口内释放资源")
		}
		time.Sleep(time.Millisecond)
	}
}

func until(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("未抵达预期阶段")
	}
}

func TestResourceCycles(t *testing.T) {
	const rounds, workers, slots = 12, 12, 4
	start := time.Now()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	initial := runtime.NumGoroutine()
	var live, active, peak, sent, opened, closed, bad atomic.Int64
	var pass atomic.Bool
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		defer active.Add(-1)
		for seen := peak.Load(); n > seen && !peak.CompareAndSwap(seen, n); seen = peak.Load() {
		}
		sent.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+marker {
			bad.Add(1)
		}
		if pass.Load() {
			io.WriteString(w, "ok")
			return
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			live.Add(1)
		case http.StateClosed:
			live.Add(-1)
		}
	}
	// 失败分支也必须先取消请求，再停掉服务。
	server.StartTLS()
	defer server.Close()
	tr := server.Client().Transport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	reading := make(chan struct{}, workers+1)
	c := client(t, gc.HTTPConfig{Origin: server.URL, Transport: transport(func(r *http.Request) (*http.Response, error) {
		resp, err := tr.RoundTrip(r)
		if err == nil {
			opened.Add(1)
			resp.Body = &body{ReadCloser: resp.Body, entered: reading, closed: &closed}
		}
		return resp, err
	}), Policy: gc.HTTPPolicy{MaxConcurrent: slots, MaxAttempts: 3, RequestTimeout: 10 * time.Second}})
	for i := range rounds {
		func() {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			results := make(chan error, workers)
			for range workers {
				go func() { results <- query(ctx, c) }()
			}
			for range slots {
				until(t, reading)
			}
			cancel()
			for range workers {
				if err := <-results; !errors.Is(err, context.Canceled) {
					t.Fatalf("第 %d 轮 %v", i, err)
				}
			}
			want := int64((i + 1) * slots)
			waitFor(t, func() bool { return live.Load() == 0 && active.Load() == 0 && opened.Load() == closed.Load() })
			if sent.Load() != want || opened.Load() != want || peak.Load() != slots || bad.Load() != 0 {
				t.Fatalf("轮次=%d 派发=%d 取得正文=%d 峰值=%d 异常认证=%d", i, sent.Load(), opened.Load(), peak.Load(), bad.Load())
			}
		}()
	}
	pass.Store(true)
	if err := query(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	tr.CloseIdleConnections()
	server.Close()
	waitFor(t, func() bool { return live.Load() == 0 && active.Load() == 0 && opened.Load() == closed.Load() })
	if sent.Load() != rounds*slots+1 || closed.Load() != sent.Load() {
		t.Fatal("恢复请求或关闭计数异常")
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	t.Logf("rounds=%d workers=%d peak=%d requests=%d bodies=%d/%d live=%d handlers=%d goroutines=%d→%d heap=%d→%d elapsed=%v", rounds, workers, peak.Load(), sent.Load(), closed.Load(), opened.Load(), live.Load(), active.Load(), initial, runtime.NumGoroutine(), before.HeapAlloc, after.HeapAlloc, time.Since(start))
}

type waitClock struct{ started chan struct{} }

func (w waitClock) Now() time.Time { return time.Now() }
func (w waitClock) Wait(ctx context.Context, _ time.Duration) error {
	w.started <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

func TestCredentialQueueAndBackoff(t *testing.T) {
	for _, stage := range []string{"sign", "backoff"} {
		t.Run(stage, func(t *testing.T) {
			var sent, sign atomic.Int64
			var ready atomic.Bool
			inside := make(chan struct{}, 2)
			cfg := gc.HTTPConfig{
				Clock:  waitClock{inside},
				Policy: gc.HTTPPolicy{MaxAttempts: 3, MaxConcurrent: 1, RequestTimeout: 10 * time.Second},
				Credentials: func(ctx context.Context, r gc.HTTPRequest) (http.Header, error) {
					sign.Add(1)
					if stage == "sign" && !ready.Load() {
						inside <- struct{}{}
						<-ctx.Done()
						return nil, ctx.Err()
					}
					return auth(ctx, r)
				},
				Transport: transport(func(*http.Request) (*http.Response, error) {
					sent.Add(1)
					status := 200
					if !ready.Load() {
						status = 503
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("ok"))}, nil
				}),
			}
			c := client(t, cfg)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			outcome := make(chan error, 1)
			go func() { outcome <- query(ctx, c) }()
			until(t, inside)
			if stage == "sign" {
				for range 3 {
					queued, stop := context.WithTimeout(t.Context(), 80*time.Millisecond)
					err := query(queued, c)
					stop()
					var detail *gc.HTTPError
					if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &detail) || detail.Stage != gc.HTTPWait || detail.Attempts != 0 {
						t.Fatalf("排队 %v", err)
					}
				}
			}
			cancel()
			if err := <-outcome; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			want := int64(0)
			if stage == "backoff" {
				want = 1
			}
			if sign.Load() != 1 || sent.Load() != want {
				t.Fatalf("取消后继续派发，签名=%d，发送=%d", sign.Load(), sent.Load())
			}
			ready.Store(true)
			if err := query(t.Context(), c); err != nil || sent.Load() != want+1 {
				t.Fatalf("恢复 %v", err)
			}
			t.Logf("取消前签名=1 派发=%d 恢复后=%d", want, sent.Load())
		})
	}
}

func TestInterruptedPage(t *testing.T) {
	var interrupted atomic.Bool
	var first, second atomic.Int64
	reading := make(chan struct{}, 1)
	c := client(t, gc.HTTPConfig{Transport: transport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/first":
			first.Add(1)
		case "/second":
			second.Add(1)
			if !interrupted.Swap(true) {
				reading <- struct{}{}
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(r.URL.Path))}, nil
	})})
	applied := 0
	consume := func(r model.Result[string], _ gc.Checkpoint) error { applied += len(r.Records); return nil }
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go func() {
		select {
		case <-reading:
			cancel()
		case <-ctx.Done():
		}
	}()
	r, err := gc.Stream(ctx, c, endpoint, selection, 2, plan, gc.Checkpoint{}, consume)
	if !errors.Is(err, context.Canceled) || r.Checkpoint.Progress().Pages != 1 || applied != 1 {
		t.Fatal(err, r.Checkpoint, applied)
	}
	raw, err := r.Checkpoint.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	var from gc.Checkpoint
	if err := from.UnmarshalBinary(raw); err != nil {
		t.Fatal(err)
	}
	r, err = gc.Stream(t.Context(), c, endpoint, selection, 2, plan, from, consume)
	if err != nil || !r.Checkpoint.Progress().Done || first.Load() != 1 || second.Load() != 2 || applied != 2 {
		t.Fatal(err, r.Checkpoint, applied)
	}
	t.Log("中断时仅确认第一页，重新加载后只读取第二页")
}
