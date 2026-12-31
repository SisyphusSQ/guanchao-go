package guanchao_test

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 时钟只推进限速和退避时间。上下文仍使用真实截止时间。
type manualClock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
}

func newClock() *manualClock {
	return &manualClock{now: time.Date(2024, time.April, 1, 1, 0, 0, 0, time.UTC)}
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) Wait(ctx context.Context, wait time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	c.waits = append(c.waits, wait)
	c.now = c.now.Add(wait)
	return nil
}

const retryOrigin = "https://example.invalid"

func repeatableRead() guanchao.HTTPRequest {
	return guanchao.HTTPRequest{Method: http.MethodGet, URL: retryOrigin + "/read", Repeatable: true}
}

func httpReply(status int, retry string) *http.Response {
	resp := &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("fixture"))}
	if retry != "" {
		resp.Header.Set("Retry-After", retry)
	}
	return resp
}

func TestHTTPRetryResignsAndRespectsServerTime(t *testing.T) {
	clock := newClock()
	reset := clock.Now().Add(5 * time.Second).Format(http.TimeFormat)
	signed, requests := 0, 0
	var summary guanchao.HTTPDiagnostic
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: clock,
		Policy: guanchao.HTTPPolicy{MaxAttempts: 3, MinInterval: 1500 * time.Millisecond},
		Credentials: func(_ context.Context, in guanchao.HTTPRequest) (http.Header, error) {
			signed++
			if string(in.Body) != "body" {
				t.Fatal("attempt signed different bytes")
			}
			in.Body[0] = 'X'
			return http.Header{"X-Signature": {fmt.Sprint(signed)}}, nil
		},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			requests++
			payload, err := io.ReadAll(req.Body)
			req.Body.Close()
			if err != nil || string(payload) != "body" || req.Header.Get("X-Signature") != fmt.Sprint(requests) {
				t.Fatal("reused signature or consumed body")
			}
			switch requests {
			case 1:
				return httpReply(429, "2"), nil
			case 2:
				return httpReply(503, reset), nil
			default:
				return httpReply(200, ""), nil
			}
		}),
		Diagnose: func(d guanchao.HTTPDiagnostic) { summary = d },
	}
	req := guanchao.HTTPRequest{Method: http.MethodPost, URL: retryOrigin + "/read", RequireAuth: true, Body: []byte("body"), Repeatable: true}
	resp, err := runHTTP(t, req, guanchao.WithHTTP(cfg))
	if err != nil || resp.StatusCode != 200 || requests != 3 || signed != 3 || summary.Attempts != requests ||
		summary.Stage != guanchao.HTTPComplete || summary.Kind != "" || summary.Exhausted != "" || summary.RetryAfter != 0 ||
		!slices.Equal(clock.waits, []time.Duration{2 * time.Second, 3 * time.Second}) {
		t.Fatalf("response=%v, summary=%v, waits=%v, error=%v", resp, summary, clock.waits, err)
	}
}

func TestHTTPRetryExhaustion(t *testing.T) {
	for _, tc := range []struct {
		name   string
		after  string
		budget guanchao.HTTPBudget
		delay  time.Duration
		waits  []time.Duration
	}{
		{"attempts", secretMarker, guanchao.HTTPAttemptBudget, time.Second, []time.Duration{250 * time.Millisecond, 500 * time.Millisecond}},
		{"request deadline", "120", guanchao.HTTPTimeBudget, 120 * time.Second, nil},
		{"caller deadline", "10", guanchao.HTTPTimeBudget, 10 * time.Second, nil},
		{"overflow", "999999999999999999999", guanchao.HTTPTimeBudget, time.Duration(1<<63 - 1), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := newClock()
			sent := 0
			cfg := guanchao.HTTPConfig{
				Source: "feed", Origin: retryOrigin, Clock: clock,
				Policy: guanchao.HTTPPolicy{MaxAttempts: 3, Backoff: 250 * time.Millisecond, RequestTimeout: 30 * time.Second},
				Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					sent++
					return httpReply(429, tc.after), nil
				}),
			}
			ctx := context.Background()
			if tc.name == "caller deadline" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
			}
			resp, err := runHTTPContext(t, ctx, repeatableRead(), guanchao.WithHTTP(cfg))
			var detail *guanchao.HTTPError
			if !errors.Is(err, model.ErrRateLimited) || errors.Is(err, context.DeadlineExceeded) ||
				!errors.As(err, &detail) || detail.Attempts != sent || detail.StatusCode != 429 || !detail.Retryable ||
				detail.Exhausted != tc.budget || detail.RetryAfter != tc.delay || sent != len(tc.waits)+1 ||
				!slices.Equal(clock.waits, tc.waits) || string(resp.Body) != "fixture" {
				t.Fatalf("error=%v, detail=%v, sent=%d, waits=%v", err, detail, sent, clock.waits)
			}
			assertRedacted(t, detail)
		})
	}
}

func TestHTTPSharedLimitStaysWithinOneClientSource(t *testing.T) {
	clock := newClock()
	calls := 0
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: clock,
		Policy: guanchao.HTTPPolicy{MinInterval: 500 * time.Millisecond},
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return httpReply(429, "4"), nil
			}
			return httpReply(200, ""), nil
		}),
	}
	feed := guanchao.WithHTTP(cfg)
	cfg.Source = "other"
	client := guanchao.NewClient(feed, guanchao.WithHTTP(cfg))
	second := guanchao.NewClient(feed)
	query := func(c *guanchao.Client, source string) func() error {
		s := guanchao.Selection{Source: source, Method: model.MethodOnline}
		registerRead(t, c, s, func(ctx context.Context) error {
			_, err := guanchao.DoHTTP(ctx, repeatableRead())
			return err
		})
		return func() error {
			_, err := guanchao.Query(context.Background(), c, sampleDaily, s, sampleRequest())
			return err
		}
	}
	firstFeed, other, secondFeed := query(client, "feed"), query(client, "other"), query(second, "feed")
	if err := firstFeed(); !errors.Is(err, model.ErrRateLimited) || calls != 1 {
		t.Fatal("default policy retried or lost the initial failure")
	}
	if other() != nil || secondFeed() != nil || len(clock.waits) != 0 {
		t.Fatal("source limit blocked another source or client")
	}
	if firstFeed() != nil || firstFeed() != nil || !slices.Equal(clock.waits, []time.Duration{4 * time.Second, 500 * time.Millisecond}) {
		t.Fatalf("source limit lost: %v", clock.waits)
	}
}

func TestHTTPOnlyTransientRepeatableReadsRetry(t *testing.T) {
	for _, tc := range []struct {
		name             string
		status, attempts int
		kind             model.ErrorKind
	}{
		{"no credentials", 0, 0, model.ErrUnauthorized},
		{"invalid request", 0, 0, model.ErrInvalidRequest},
		{"invalid policy", 0, 0, model.ErrInvalidRequest},
		{"nonrepeatable", 503, 1, model.ErrProtocol},
		{"unauthorized", 401, 1, model.ErrUnauthorized},
		{"forbidden", 403, 1, model.ErrUnauthorized},
		{"bad request", 400, 1, model.ErrProtocol},
		{"redirect", 307, 1, model.ErrProtocol},
		{"certificate", 0, 1, model.ErrTransport},
		{"permanent transport", 0, 1, model.ErrTransport},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := newClock()
			requests := 0
			cfg := guanchao.HTTPConfig{
				Source: "feed", Origin: retryOrigin, Clock: clock,
				Policy: guanchao.HTTPPolicy{MaxAttempts: 4},
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					requests++
					switch tc.name {
					case "certificate":
						return nil, x509.UnknownAuthorityError{}
					case "permanent transport":
						return nil, errors.New(secretMarker)
					}
					return httpReply(tc.status, ""), nil
				}),
			}
			req := repeatableRead()
			switch tc.name {
			case "no credentials":
				req.RequireAuth = true
			case "invalid request":
				req.Method = http.MethodDelete
			case "invalid policy":
				cfg.Policy.Backoff = -time.Second
			case "nonrepeatable":
				req.Method, req.Repeatable = http.MethodPost, false
			}
			_, err := runHTTP(t, req, guanchao.WithHTTP(cfg))
			var detail *guanchao.HTTPError
			if !errors.Is(err, tc.kind) || !errors.As(err, &detail) || detail.Retryable || detail.Exhausted != "" ||
				detail.Attempts != requests || requests != tc.attempts || len(clock.waits) != 0 {
				t.Fatalf("error=%v, detail=%v, sent=%d", err, detail, requests)
			}
		})
	}
}

func TestHTTPDoesNotReplayProviderOrParser(t *testing.T) {
	calls := 0
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: newClock(),
		Policy: guanchao.HTTPPolicy{MaxAttempts: 3},
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			return httpReply(200, ""), nil
		}),
	}
	c := guanchao.NewClient(guanchao.WithHTTP(cfg))
	s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	registerRead(t, c, s, func(ctx context.Context) error {
		if _, err := guanchao.DoHTTP(ctx, repeatableRead()); err != nil {
			return err
		}
		return model.ErrParse
	})
	q := sampleRequest()
	q.Period = "hour"
	if _, err := guanchao.Query(context.Background(), c, sampleDaily, s, q); !errors.Is(err, model.ErrUnsupported) || calls != 0 {
		t.Fatal("unsupported query reached transport")
	}
	if _, err := guanchao.Query(context.Background(), c, sampleDaily, s, sampleRequest()); !errors.Is(err, model.ErrParse) || calls != 1 {
		t.Fatal("provider or parser was replayed")
	}
}

func TestHTTPTemporaryNetworkFailuresCloseBeforeRetry(t *testing.T) {
	clock := newClock()
	var interrupted *leakingBody
	calls := 0
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: clock,
		Policy: guanchao.HTTPPolicy{MaxAttempts: 3, MaxConcurrent: 1},
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case 1:
				return nil, &net.DNSError{IsTimeout: true, Name: secretMarker}
			case 2:
				interrupted = &leakingBody{reader: io.MultiReader(strings.NewReader(secretMarker), failingReader{io.ErrUnexpectedEOF})}
				return &http.Response{StatusCode: 200, Body: interrupted}, nil
			default:
				if !interrupted.closed {
					t.Fatal("previous response is still open")
				}
				return httpReply(200, ""), nil
			}
		}),
	}
	got, err := runHTTP(t, repeatableRead(), guanchao.WithHTTP(cfg))
	if err != nil || string(got.Body) != "fixture" || calls != 3 || !slices.Equal(clock.waits, []time.Duration{time.Second, 2 * time.Second}) {
		t.Fatalf("response=%v, error=%v, calls=%d, waits=%v", got, err, calls, clock.waits)
	}
}

func TestHTTPAttemptTimeoutAllowsFreshAttempt(t *testing.T) {
	calls := 0
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: newClock(),
		Policy: guanchao.HTTPPolicy{AttemptTimeout: 100 * time.Millisecond, MaxAttempts: 2, RequestTimeout: 5 * time.Second},
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			if r.Context().Err() != nil {
				t.Fatal("next attempt inherited the expired deadline")
			}
			return httpReply(200, ""), nil
		}),
	}
	if _, err := runHTTP(t, repeatableRead(), guanchao.WithHTTP(cfg)); err != nil || calls != 2 {
		t.Fatalf("timeout did not allow a fresh attempt: %v, calls=%d", err, calls)
	}
}

type waitingClock struct {
	*manualClock
	waiting chan struct{}
}

func (c *waitingClock) Wait(ctx context.Context, delay time.Duration) error {
	close(c.waiting)
	<-ctx.Done()
	return ctx.Err()
}

func TestHTTPCancelDuringWait(t *testing.T) {
	for _, retry := range []bool{false, true} {
		t.Run(fmt.Sprintf("retry=%t", retry), func(t *testing.T) {
			clock := &waitingClock{manualClock: newClock(), waiting: make(chan struct{})}
			requests := 0
			cfg := guanchao.HTTPConfig{
				Source: "feed", Origin: retryOrigin, Clock: clock,
				Policy: guanchao.HTTPPolicy{MaxAttempts: 3, MinInterval: time.Second},
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					requests++
					if retry {
						return httpReply(429, "3"), nil
					}
					return httpReply(200, ""), nil
				}),
			}
			c := guanchao.NewClient(guanchao.WithHTTP(cfg))
			s := guanchao.Selection{Source: cfg.Source, Method: model.MethodOnline}
			registerRead(t, c, s, func(ctx context.Context) error {
				_, err := guanchao.DoHTTP(ctx, repeatableRead())
				return err
			})
			if !retry {
				if _, err := guanchao.Query(context.Background(), c, sampleDaily, s, sampleRequest()); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := guanchao.Query(ctx, c, sampleDaily, s, sampleRequest())
				done <- err
			}()
			select {
			case <-clock.waiting:
				cancel()
			case <-time.After(3 * time.Second):
				t.Fatal("did not begin waiting")
			}
			err := <-done
			var detail *guanchao.HTTPError
			if !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrCanceled) || !errors.As(err, &detail) ||
				detail.Stage != guanchao.HTTPWait || requests != 1 || detail.Exhausted != "" {
				t.Fatalf("err=%v, detail=%v, sent=%d", err, detail, requests)
			}
			if retry && (!errors.Is(err, model.ErrRateLimited) || detail.Attempts != 1 || detail.StatusCode != 429) {
				t.Fatal("cancellation lost the previous limit")
			}
			if !retry && detail.Attempts != 0 {
				t.Fatal("rate wait used a request")
			}
		})
	}
}

type observedReader struct {
	io.ReadCloser
	once    sync.Once
	started chan struct{}
}

func (r *observedReader) Read(buf []byte) (int, error) {
	r.once.Do(func() { close(r.started) })
	return r.ReadCloser.Read(buf)
}

func TestHTTPCancelReadAndReleaseQueue(t *testing.T) {
	var requests atomic.Int32
	started := make(chan struct{})
	disconnected := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			close(disconnected)
			return
		}
		fmt.Fprint(w, "fixture")
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: server.URL,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MaxAttempts: 3, RequestTimeout: 5 * time.Second},
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			resp, err := server.Client().Transport.RoundTrip(r)
			if err == nil && requests.Load() == 1 {
				resp.Body = &observedReader{ReadCloser: resp.Body, started: started}
			}
			return resp, err
		}),
	}
	client := guanchao.NewClient(guanchao.WithHTTP(cfg))
	s := guanchao.Selection{Source: cfg.Source, Method: model.MethodOnline}
	registerRead(t, client, s, func(ctx context.Context) error {
		_, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: server.URL + "/read", Repeatable: true})
		return err
	})
	query := func(ctx context.Context) error {
		_, err := guanchao.Query(ctx, client, sampleDaily, s, sampleRequest())
		return err
	}
	done := make(chan error, 1)
	go func() { done <- query(ctx) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("response was not read")
	}
	queued, stop := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stop()
	err := query(queued)
	var waiting *guanchao.HTTPError
	if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &waiting) || waiting.Attempts != 0 ||
		waiting.Stage != guanchao.HTTPWait || waiting.Exhausted != guanchao.HTTPTimeBudget {
		t.Fatalf("queue deadline: %v, %v", err, waiting)
	}
	cancel()
	err = <-done
	var first *guanchao.HTTPError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &first) || first.Stage != guanchao.HTTPRead ||
		first.Attempts != 1 || first.Retryable || requests.Load() != 1 {
		t.Fatalf("read was not canceled: %v, %v", err, first)
	}
	select {
	case <-disconnected:
	case <-time.After(3 * time.Second):
		t.Fatal("connection remained open")
	}
	if err := query(context.Background()); err != nil || requests.Load() != 2 {
		t.Fatal("canceled requests retained their slots")
	}
}

func TestHTTPFollowUpAfterSuccessfulResponse(t *testing.T) {
	clock := newClock()
	var events []guanchao.HTTPDiagnostic
	var sent int
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: clock, Policy: guanchao.HTTPPolicy{MaxAttempts: 2, MinInterval: time.Second},
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			sent++
			switch sent {
			case 1:
				reply := httpReply(200, "2")
				reply.Header.Add("Retry-After", clock.Now().Add(4*time.Second).Format(http.TimeFormat))
				return reply, nil
			case 2:
				return httpReply(200, "0"), nil
			default:
				return httpReply(200, "90"), nil
			}
		}),
		Diagnose: func(event guanchao.HTTPDiagnostic) { events = append(events, event) },
	}
	client := guanchao.NewClient(guanchao.WithHTTP(cfg))
	read := quotaQuery(t, client, "feed", repeatableRead())
	for _, delay := range []time.Duration{4 * time.Second, 0, 90 * time.Second} {
		if err := read(t.Context()); err != nil {
			t.Fatal(err)
		}
		d := events[len(events)-1]
		if d.Stage != guanchao.HTTPComplete || d.Kind != "" || d.Retryable || d.Attempts != 1 || d.RetryAfter != delay {
			t.Fatalf("successful read: %v", d)
		}
	}
	var detail *guanchao.HTTPError
	err := read(t.Context())
	if !errors.Is(err, model.ErrRateLimited) || !errors.As(err, &detail) || detail.Attempts != 0 || detail.RetryAfter != 90*time.Second || sent != 3 ||
		!slices.Equal(clock.waits, []time.Duration{4 * time.Second, time.Second}) {
		t.Fatalf("next read: %v, sent=%d, waits=%v", err, sent, clock.waits)
	}
}

func TestHTTPCanceledReadKeepsSourceRestriction(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   model.ErrorKind
	}{
		{http.StatusUnauthorized, model.ErrUnauthorized},
		{http.StatusForbidden, model.ErrUnauthorized},
		{http.StatusTooManyRequests, model.ErrRateLimited},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			cfg := guanchao.HTTPConfig{
				Source: "feed", Origin: retryOrigin, Clock: newClock(),
				Policy: guanchao.HTTPPolicy{MaxAttempts: 3},
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					calls++
					res := httpReply(tc.status, "90")
					cancel() // 状态已确定，任务在响应体交付前取消。
					return res, nil
				}),
			}
			resp, err := runHTTPContext(t, ctx, repeatableRead(), guanchao.WithHTTP(cfg))
			var detail *guanchao.HTTPError
			if !errors.As(err, &detail) || !errors.Is(err, context.Canceled) || !errors.Is(err, tc.want) ||
				detail.StatusCode != tc.status || detail.Retryable ||
				calls != 1 || len(resp.Body) != 0 {
				t.Fatalf("取消后状态或限制丢失：%v，诊断 %v，发送 %d 次", err, detail, calls)
			}
			if tc.status == http.StatusForbidden && !errors.Is(err, guanchao.ErrPermissionDenied) {
				t.Fatal("未保留权限不足原因")
			}
			if tc.status == http.StatusTooManyRequests && detail.RetryAfter != 90*time.Second {
				t.Fatal("未保留服务端等待时间", detail)
			}
		})
	}
}
