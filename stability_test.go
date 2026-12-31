package guanchao_test

import (
	"context"
	"errors"
	"fmt"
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

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 在响应头已达、正文仍未读完时触发取消。统计实际关闭的正文，不靠延时猜测读写时序。
type watchedBody struct {
	io.ReadCloser
	once    sync.Once
	reading chan<- struct{}
	closed  *atomic.Int32
}

func (b *watchedBody) Read(p []byte) (int, error) {
	b.once.Do(func() { b.reading <- struct{}{} })
	return b.ReadCloser.Read(p)
}

func (b *watchedBody) Close() error {
	err := b.ReadCloser.Close()
	b.closed.Add(1)
	return err
}

func TestRepeatedCancellation(t *testing.T) {
	const rounds, parallel, workers = 12, 3, 9
	before := runtime.NumGoroutine()
	var sent, opened, closed, connections, active, badAuth atomic.Int32
	var finish atomic.Bool
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		active.Add(1)
		defer active.Add(-1)
		sent.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+secretMarker {
			badAuth.Add(1)
		}
		if finish.Load() {
			io.WriteString(w, "done")
			return
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			connections.Add(1)
		case http.StateClosed:
			connections.Add(-1)
		}
	}
	server.StartTLS()
	defer server.Close()
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	defer transport.CloseIdleConnections()

	reading := make(chan struct{}, workers)
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: server.URL,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: parallel, MaxAttempts: 3, RequestTimeout: 10 * time.Second},
		Credentials: func(context.Context, guanchao.HTTPRequest) (http.Header, error) {
			return http.Header{"Authorization": {"Bearer " + secretMarker}}, nil
		},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			resp, err := transport.RoundTrip(req)
			if err == nil {
				opened.Add(1)
				resp.Body = &watchedBody{ReadCloser: resp.Body, reading: reading, closed: &closed}
			}
			return resp, err
		}),
	}
	c := guanchao.NewClient(guanchao.WithHTTP(cfg))
	s := guanchao.Selection{Source: cfg.Source, Method: model.MethodOnline}
	registerRead(t, c, s, func(ctx context.Context) error {
		_, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: server.URL + "/read", RequireAuth: true, Repeatable: true})
		return err
	})
	query := func(ctx context.Context) error {
		_, err := guanchao.Query(ctx, c, sampleDaily, s, sampleRequest())
		return err
	}
	runRound := func(round int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		results := make(chan error, workers)
		for range workers {
			go func() { results <- query(ctx) }()
		}
		for range parallel {
			select {
			case <-reading:
			case <-ctx.Done():
				t.Fatal("并发名额未释放或响应未能进入读取阶段")
			}
		}
		cancel()
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		for range workers {
			select {
			case err := <-results:
				if !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrCanceled) || strings.Contains(fmt.Sprint(err), secretMarker) {
					t.Fatal("取消分类或错误脱敏异常")
				}
				var detail *guanchao.HTTPError
				if errors.As(err, &detail) {
					assertRedacted(t, detail)
				}
			case <-timer.C:
				t.Fatal("仍有请求未完成")
			}
		}
		want := int32(round * parallel)
		if opened.Load() != want || closed.Load() != want || sent.Load() != want {
			t.Fatalf("第 %d 轮发送 %d，正文打开 %d，关闭 %d", round, sent.Load(), opened.Load(), closed.Load())
		}
	}
	for i := 1; i <= rounds; i++ {
		runRound(i)
	}
	finish.Store(true)
	if err := query(context.Background()); err != nil {
		t.Fatal("并发取消后无法使用同一来源", err)
	}
	transport.CloseIdleConnections()
	server.Close()
	if badAuth.Load() != 0 || active.Load() != 0 || connections.Load() != 0 || sent.Load() != rounds*parallel+1 ||
		opened.Load() != sent.Load() || closed.Load() != opened.Load() {
		t.Fatal("取消后仍有活动连接、处理任务或响应体，或凭据串用")
	}
	t.Logf("取消 %d 轮共 %d 项，实际发出 %d 次含末次成功，正文打开/关闭 %d/%d，活动连接 %d，活动处理器 %d，测试进程 goroutine %d → %d",
		rounds, rounds*workers, sent.Load(), opened.Load(), closed.Load(), connections.Load(), active.Load(), before, runtime.NumGoroutine())
}
