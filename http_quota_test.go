package guanchao_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func quotaQuery(t *testing.T, c *guanchao.Client, source string, request guanchao.HTTPRequest) func(context.Context) error {
	t.Helper()
	s := guanchao.Selection{Source: source, Method: model.MethodOnline}
	registerRead(t, c, s, func(ctx context.Context) error {
		_, err := guanchao.DoHTTP(ctx, request)
		return err
	})
	return func(ctx context.Context) error {
		_, err := guanchao.Query(ctx, c, sampleDaily, s, sampleRequest())
		return err
	}
}

func TestHTTPQuotaWindowsAndSourceIsolation(t *testing.T) {
	clock := newClock()
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: clock,
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return httpReply(200, ""), nil
		}),
	}
	windows := []guanchao.HTTPWindow{{Requests: 2, Period: 4 * time.Second}, {Requests: 3, Period: 9 * time.Second}}
	feed := guanchao.WithHTTP(cfg)
	quota := guanchao.WithHTTPQuota(cfg.Source, windows...)
	cfg.Source = "other"
	left := guanchao.NewClient(quota, feed, guanchao.WithHTTP(cfg), guanchao.WithHTTPQuota(cfg.Source, windows...))
	windows[0].Requests = 500
	right := guanchao.NewClient(feed, quota)
	read := quotaQuery(t, left, "feed", repeatableRead())
	other := quotaQuery(t, left, "other", repeatableRead())
	second := quotaQuery(t, right, "feed", repeatableRead())
	for _, get := range []func(context.Context) error{read, read, other, second, read, read, read, read} {
		if err := get(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(clock.waits, []time.Duration{4 * time.Second, 5 * time.Second, 4 * time.Second}) {
		t.Fatalf("waits=%v", clock.waits)
	}
}

func TestHTTPQuotaConfiguration(t *testing.T) {
	option := guanchao.WithHTTP(guanchao.HTTPConfig{Source: "feed", Origin: retryOrigin,
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("unexpected send")
			return nil, nil
		})})
	valid := guanchao.WithHTTPQuota("feed", guanchao.HTTPWindow{Requests: 1, Period: time.Second})
	for _, opts := range [][]guanchao.Option{
		{option, guanchao.WithHTTPQuota("feed")},
		{guanchao.WithHTTPQuota("feed", guanchao.HTTPWindow{Period: time.Second}), option},
		{option, guanchao.WithHTTPQuota("feed", guanchao.HTTPWindow{Requests: 1, Period: -1})},
		{valid, option, valid}, {valid, valid, option}, {valid, option, option},
	} {
		if _, err := runHTTP(t, repeatableRead(), opts...); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatalf("configuration accepted: %v", err)
		}
	}
	if _, err := runHTTP(t, repeatableRead(), valid); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("a quota granted HTTP access: %v", err)
	}
}

func TestHTTPQuotaConcurrentSends(t *testing.T) {
	var count atomic.Int32
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: newClock(),
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			count.Add(1)
			return httpReply(200, ""), nil
		}),
	}
	c := guanchao.NewClient(guanchao.WithHTTP(cfg), guanchao.WithHTTPQuota("feed", guanchao.HTTPWindow{Requests: 2, Period: time.Minute}))
	read := quotaQuery(t, c, "feed", repeatableRead())
	done := make(chan error, 20)
	for range cap(done) {
		go func() { done <- read(t.Context()) }()
	}
	accepted := 0
	for range cap(done) {
		err := <-done
		if err == nil {
			accepted++
			continue
		}
		var detail *guanchao.HTTPError
		if !errors.Is(err, model.ErrRateLimited) || !errors.As(err, &detail) || detail.Attempts != 0 || detail.RetryAfter != time.Minute || detail.Exhausted != guanchao.HTTPTimeBudget {
			t.Fatalf("unexpected error: %v, detail=%v", err, detail)
		}
	}
	if accepted != 2 || count.Load() != 2 {
		t.Fatalf("accepted=%d sent=%d", accepted, count.Load())
	}
}

func TestHTTPQuotaDiscardStaleSignature(t *testing.T) {
	clock := newClock()
	var signed atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	var sent []string
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: clock, Policy: guanchao.HTTPPolicy{MaxAttempts: 3},
		Credentials: func(ctx context.Context, _ guanchao.HTTPRequest) (http.Header, error) {
			n := signed.Add(1)
			if n == 1 {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return http.Header{"X-Signature": {fmt.Sprint(n)}}, nil
		},
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			sent = append(sent, r.Header.Get("X-Signature"))
			return httpReply(200, ""), nil
		}),
	}
	request := repeatableRead()
	request.RequireAuth = true
	c := guanchao.NewClient(guanchao.WithHTTP(cfg), guanchao.WithHTTPQuota("feed", guanchao.HTTPWindow{Requests: 1, Period: 3 * time.Second}))
	read := quotaQuery(t, c, "feed", request)
	done := make(chan error, 1)
	go func() { done <- read(t.Context()) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("did not start signing")
	}
	err := read(t.Context())
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	err = <-done
	var detail *guanchao.HTTPError
	if !errors.Is(err, model.ErrRateLimited) || !errors.As(err, &detail) || detail.Stage != guanchao.HTTPWait || detail.RetryAfter != 3*time.Second || detail.Attempts != 0 || !detail.Retryable || detail.Exhausted != "" || len(clock.waits) != 0 {
		t.Fatalf("delayed a signed request: err=%v detail=%v waits=%v", err, detail, clock.waits)
	}
	if err := read(t.Context()); err != nil || !slices.Equal(sent, []string{"2", "3"}) || !slices.Equal(clock.waits, []time.Duration{3 * time.Second}) {
		t.Fatalf("sent=%v waits=%v err=%v", sent, clock.waits, err)
	}
}

func TestHTTPQuotaDoesNotChargeFileHost(t *testing.T) {
	const cdn = "https://files.example.invalid"
	clock := newClock()
	sent := 0
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: clock, Policy: guanchao.HTTPPolicy{MinInterval: time.Second, MaxAttempts: 2},
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			sent++
			if sent == 2 {
				return httpReply(503, "3"), nil
			}
			return httpReply(200, ""), nil
		}),
	}
	c := guanchao.NewClient(guanchao.WithPublicDownload(cfg, cdn), guanchao.WithHTTPQuota("feed", guanchao.HTTPWindow{Requests: 1, Period: time.Minute}))
	s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	registerRead(t, c, s, func(ctx context.Context) error {
		for _, origin := range []string{retryOrigin, cdn, retryOrigin} {
			req := repeatableRead()
			req.URL = origin + "/file"
			if _, err := guanchao.DoHTTP(ctx, req); err != nil {
				return err
			}
		}
		return nil
	})
	_, err := guanchao.Query(t.Context(), c, sampleDaily, s, sampleRequest())
	var detail *guanchao.HTTPError
	if !errors.Is(err, model.ErrRateLimited) || !errors.As(err, &detail) || detail.RetryAfter != 56*time.Second || detail.Attempts != 0 || sent != 3 || !slices.Equal(clock.waits, []time.Duration{time.Second, 3 * time.Second}) {
		t.Fatalf("sent=%d waits=%v err=%v detail=%v", sent, clock.waits, err, detail)
	}
}

func TestHTTPQuotaCountsOnlySends(t *testing.T) {
	signed, sent := 0, 0
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: retryOrigin, Clock: newClock(), Policy: guanchao.HTTPPolicy{MaxAttempts: 2},
		Credentials: func(ctx context.Context, in guanchao.HTTPRequest) (http.Header, error) {
			signed++
			if signed == 1 {
				return nil, model.ErrUnauthorized
			}
			return testCredentials(ctx, in)
		},
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			sent++
			return httpReply(429, "2"), nil
		}),
	}
	request := repeatableRead()
	request.RequireAuth = true
	c := guanchao.NewClient(guanchao.WithHTTP(cfg), guanchao.WithHTTPQuota("feed", guanchao.HTTPWindow{Requests: 1, Period: time.Minute}))
	read := quotaQuery(t, c, "feed", request)
	if err := read(t.Context()); !errors.Is(err, model.ErrUnauthorized) || sent != 0 {
		t.Fatalf("credential failure caused a send: sent=%d err=%v", sent, err)
	}
	var detail *guanchao.HTTPError
	err := read(t.Context())
	if !errors.Is(err, model.ErrRateLimited) || !errors.As(err, &detail) || detail.StatusCode != 429 ||
		detail.Attempts != 1 || detail.RetryAfter != time.Minute || detail.Exhausted != guanchao.HTTPTimeBudget || signed != 2 || sent != 1 {
		t.Fatalf("signed=%d sent=%d detail=%v err=%v", signed, sent, detail, err)
	}
}
