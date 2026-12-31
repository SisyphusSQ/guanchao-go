package guanchao_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestTokenLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		initial := guanchao.AccessToken{Value: secretMarker, ExpiresAt: time.Now().Add(time.Minute)}
		var loads atomic.Int32
		release := make(chan struct{})
		src := guanchao.NewTokenSource(initial, func(context.Context) (guanchao.AccessToken, error) {
			loads.Add(1)
			<-release
			return guanchao.AccessToken{Value: "new-token"}, nil
		})
		assertRedacted(t, initial)
		assertRedacted(t, src)
		if v, err := src.Token(t.Context()); err != nil || v != initial.Value || loads.Load() != 0 {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		results := make(chan error, 8)
		for range 8 {
			go func() {
				v, err := src.Token(t.Context())
				if err == nil && v != "new-token" {
					err = errors.New("stale token")
				}
				results <- err
			}()
		}
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		stopped := make(chan error, 1)
		go func() { _, err := src.Token(ctx); stopped <- err }()
		synctest.Wait()
		cancel()
		if err := <-stopped; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		close(release)
		for range 8 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		if loads.Load() != 1 {
			t.Fatal("multiple refreshes")
		}
		src.Revoke()
		if v, err := src.Token(t.Context()); v != "" || !errors.Is(err, guanchao.ErrCredentialRevoked) {
			t.Fatal(err)
		}
	})
}

func TestRevokeDuringRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := guanchao.NewTokenSource(guanchao.AccessToken{}, func(ctx context.Context) (guanchao.AccessToken, error) {
			<-ctx.Done()
			return guanchao.AccessToken{Value: secretMarker}, nil
		})
		results := make(chan error, 2)
		for range 2 {
			go func() { _, err := src.Token(t.Context()); results <- err }()
		}
		synctest.Wait()
		src.Revoke()
		for range 2 {
			if err := <-results; !errors.Is(err, guanchao.ErrCredentialRevoked) {
				t.Fatal(err)
			}
		}
	})
}

func TestCredentialStatusAtTransport(t *testing.T) {
	expired := guanchao.NewTokenSource(guanchao.AccessToken{Value: secretMarker, ExpiresAt: time.Now().Add(-time.Minute)}, nil)
	revoked := guanchao.NewTokenSource(guanchao.AccessToken{Value: secretMarker}, nil)
	revoked.Revoke()
	remote := fmt.Errorf("https://%s.invalid/?signature=%s", secretMarker, secretMarker)
	failed := guanchao.NewTokenSource(guanchao.AccessToken{}, func(context.Context) (guanchao.AccessToken, error) { return guanchao.AccessToken{}, remote })
	valid := guanchao.NewTokenSource(guanchao.AccessToken{Value: secretMarker}, nil)
	for _, tc := range []struct {
		name   string
		src    guanchao.TokenSource
		status int
		reason error
	}{
		{"missing", guanchao.TokenSource{}, 0, guanchao.ErrCredentialMissing},
		{"expired", expired, 0, guanchao.ErrCredentialExpired},
		{"revoked", revoked, 0, guanchao.ErrCredentialRevoked},
		{"refresh", failed, 0, guanchao.ErrCredentialRefresh},
		{"forbidden", valid, 403, guanchao.ErrPermissionDenied},
		{"unknown-unauthorized", valid, 401, model.ErrUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			config := guanchao.HTTPConfig{
				Source: "feed", Origin: "https://example.invalid",
				Policy: guanchao.HTTPPolicy{MaxAttempts: 3},
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					requests++
					return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(""))}, nil
				}),
				Credentials: func(ctx context.Context, _ guanchao.HTTPRequest) (http.Header, error) {
					value, err := tc.src.Token(ctx)
					if err != nil {
						return nil, err
					}
					return http.Header{"Authorization": {"Bearer " + value}}, nil
				},
				Diagnose: func(d guanchao.HTTPDiagnostic) { assertRedacted(t, d) },
			}
			_, err := runHTTP(t, guanchao.HTTPRequest{Method: http.MethodGet, URL: config.Origin + "/?key=" + secretMarker, RequireAuth: true, Repeatable: true}, guanchao.WithHTTP(config))
			assertRedacted(t, err)
			if !errors.Is(err, model.ErrUnauthorized) || !errors.Is(err, tc.reason) || errors.Is(err, remote) {
				t.Fatal(err)
			}
			if tc.status == 401 && errors.Is(err, guanchao.ErrCredentialExpired) {
				t.Fatal("unexpected expiry")
			}
			if tc.status == 0 && requests != 0 || tc.status != 0 && requests != 1 {
				t.Fatal(requests)
			}
		})
	}
}

func TestRefreshFailureShared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		release := make(chan struct{})
		src := guanchao.NewTokenSource(guanchao.AccessToken{}, func(context.Context) (guanchao.AccessToken, error) {
			calls.Add(1)
			<-release
			return guanchao.AccessToken{}, fmt.Errorf("%s: %w", secretMarker, context.DeadlineExceeded)
		})
		results := make(chan error, 4)
		for range 4 {
			go func() { _, err := src.Token(t.Context()); results <- err }()
		}
		synctest.Wait()
		close(release)
		for range 4 {
			err := <-results
			assertRedacted(t, err)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
		}
		if calls.Load() != 1 {
			t.Fatal("refresh retries amplified by waiters")
		}
	})
}

func TestDenialWinsOverLeaderCancellation(t *testing.T) {
	for _, reason := range []error{guanchao.ErrCredentialRevoked, guanchao.ErrPermissionDenied} {
		t.Run(reason.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls atomic.Int32
				src := guanchao.NewTokenSource(guanchao.AccessToken{}, func(ctx context.Context) (guanchao.AccessToken, error) {
					if calls.Add(1) > 1 {
						return guanchao.AccessToken{Value: secretMarker}, nil
					}
					<-ctx.Done()
					return guanchao.AccessToken{}, errors.Join(ctx.Err(), reason)
				})
				ctx, cancel := context.WithCancel(t.Context())
				leader, waiter := make(chan error, 1), make(chan error, 1)
				go func() { _, err := src.Token(ctx); leader <- err }()
				synctest.Wait()
				go func() { _, err := src.Token(t.Context()); waiter <- err }()
				synctest.Wait()
				cancel()
				if err := <-leader; !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if err := <-waiter; !errors.Is(err, reason) || calls.Load() != 1 {
					t.Fatal(err)
				}
				if reason == guanchao.ErrCredentialRevoked {
					if value, err := src.Token(t.Context()); value != "" || !errors.Is(err, guanchao.ErrCredentialRevoked) || calls.Load() != 1 {
						t.Fatal(err, calls.Load())
					}
				}
			})
		})
	}
}
