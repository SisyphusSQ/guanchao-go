package guanchao_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func registerRead(t *testing.T, c *guanchao.Client, s guanchao.Selection, read func(context.Context) error) {
	t.Helper()
	scope, err := dailyScope(sampleRequest())
	if err != nil {
		t.Fatal(err)
	}
	fetch := dayFetch(func(ctx context.Context, q dailyRequest, _ string) (dayPage, error) {
		if err := read(ctx); err != nil {
			return dayPage{}, err
		}
		return samplePage(q, s.Source, s.Method, model.DecimalFromInt(10)), nil
	})
	if err := guanchao.Register(c, sampleDaily, s.Source, s.Method, []guanchao.Scope{scope}, fetch); err != nil {
		t.Fatal(err)
	}
}

func runHTTP(t *testing.T, request guanchao.HTTPRequest, opts ...guanchao.Option) (guanchao.HTTPResponse, error) {
	t.Helper()
	return runHTTPContext(t, context.Background(), request, opts...)
}

func runHTTPContext(t *testing.T, ctx context.Context, request guanchao.HTTPRequest, opts ...guanchao.Option) (guanchao.HTTPResponse, error) {
	t.Helper()
	c := guanchao.NewClient(opts...)
	s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	var response guanchao.HTTPResponse
	registerRead(t, c, s, func(ctx context.Context) error {
		var err error
		response, err = guanchao.DoHTTP(ctx, request)
		return err
	})
	_, err := guanchao.Query(ctx, c, sampleDaily, s, sampleRequest())
	return response, err
}

func TestPublicDownloadOnlyAllowsExplicitAnonymousGETs(t *testing.T) {
	const api = "https://api.example.invalid"
	const cdn = "https://cdn.example.invalid"
	calls := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected credentials or method")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	cfg := guanchao.HTTPConfig{Source: "feed", Origin: api, Transport: transport}
	allow := guanchao.WithPublicDownload(cfg, cdn)
	for _, target := range []string{api + "/link", cdn + "/daily?temporary=fixture"} {
		if _, err := runHTTP(t, guanchao.HTTPRequest{Method: http.MethodGet, URL: target}, allow); err != nil {
			t.Fatal(err)
		}
	}
	get := guanchao.HTTPRequest{Method: http.MethodGet, URL: cdn}
	for _, req := range []guanchao.HTTPRequest{
		{Method: http.MethodPost, URL: api},
		{Method: http.MethodGet, URL: cdn, Body: []byte("data")},
		{Method: http.MethodGet, URL: cdn, RequireAuth: true},
		{Method: http.MethodGet, URL: cdn + ".evil.invalid"},
		{Method: http.MethodGet, URL: "https://user@cdn.example.invalid"},
		{Method: http.MethodGet, URL: "https:///relative"},
	} {
		if _, err := runHTTP(t, req, allow); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatalf("accepted unsafe request: %v", err)
		}
	}
	withAuth := cfg
	withAuth.Credentials = func(context.Context, guanchao.HTTPRequest) (http.Header, error) {
		t.Fatal("unexpected signing")
		return nil, nil
	}
	for _, opt := range []guanchao.Option{
		guanchao.WithHTTP(cfg),
		guanchao.WithPublicDownload(cfg, ""),
		guanchao.WithPublicDownload(cfg, cdn+"/path"),
		guanchao.WithPublicDownload(withAuth, cdn),
	} {
		if _, err := runHTTP(t, get, opt); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatalf("file host accepted without safe binding: %v", err)
		}
	}
	if calls != 2 {
		t.Fatalf("sent %d requests, want 2", calls)
	}
}

func TestHTTPIsolatesAccountsAndSources(t *testing.T) {
	defaultClient, defaultTransport := http.DefaultClient, http.DefaultTransport
	var received, signed, completed atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		key := strings.TrimPrefix(r.URL.Path, "/daily/")
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || string(body) != "sample" || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Authorization") != "Bearer test-"+key || r.Header.Get("X-Signature") != "signed-"+key ||
			r.Header.Get("Cookie") != "" {
			t.Error("the server saw different request bytes, account or source")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Set-Cookie", "account=fixture")
		fmt.Fprint(w, "fixture")
	}))
	defer server.Close()

	const rounds = 6
	var tasks []func()
	for _, account := range []string{"one", "two"} {
		var options []guanchao.Option
		for _, source := range []string{"feed", "other"} {
			key := account + "/" + source
			transport := server.Client().Transport.(*http.Transport).Clone()
			defer transport.CloseIdleConnections()
			options = append(options, guanchao.WithHTTP(guanchao.HTTPConfig{
				Source: source, Origin: server.URL, Transport: transport,
				Credentials: func(ctx context.Context, in guanchao.HTTPRequest) (http.Header, error) {
					signed.Add(1)
					if in.URL != server.URL+"/daily/"+key || string(in.Body) != "sample" || ctx.Err() != nil {
						t.Error("credential provider received an unexpected request")
					}
					in.Body[0] = 'X'
					return http.Header{"Authorization": {"Bearer test-" + key}, "X-Signature": {"signed-" + key}}, nil
				},
				Diagnose: func(event guanchao.HTTPDiagnostic) {
					if event.Source != source || event.Stage != guanchao.HTTPComplete || event.StatusCode != 200 || event.Kind != "" {
						t.Error("diagnostic did not match this source")
					}
					completed.Add(1)
				},
			}))
		}
		c := guanchao.NewClient(options...)
		for _, source := range []string{"feed", "other"} {
			s := guanchao.Selection{Source: source, Method: model.MethodOnline}
			registerRead(t, c, s, func(ctx context.Context) error {
				got, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{
					Method: http.MethodPost, URL: server.URL + "/daily/" + account + "/" + source,
					ContentType: "application/json", Body: []byte("sample"), RequireAuth: true, Repeatable: true,
				})
				if err == nil && string(got.Body) != "fixture" {
					t.Error("missing response")
				}
				return err
			})
			if err := guanchao.Check(c, sampleDaily, s, sampleRequest()); err != nil {
				t.Fatal(err)
			}
			tasks = append(tasks, func() {
				for range rounds {
					if _, err := guanchao.Query(context.Background(), c, sampleDaily, s, sampleRequest()); err != nil {
						t.Error(err)
					}
				}
			})
		}
	}
	if received.Load()+signed.Load()+completed.Load() != 0 {
		t.Fatal("configuration, registration or capability check triggered a request")
	}
	var wg sync.WaitGroup
	for _, run := range tasks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run()
		}()
	}
	wg.Wait()
	if want := int32(len(tasks) * rounds); received.Load() != want || signed.Load() != want || completed.Load() != want {
		t.Fatalf("got %d requests, %d signatures, %d summaries", received.Load(), signed.Load(), completed.Load())
	}
	if http.DefaultClient != defaultClient || http.DefaultTransport != defaultTransport {
		t.Fatal("changed process-wide HTTP defaults")
	}
}

const secretMarker = "private-fixture-marker"

func assertRedacted(t *testing.T, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal("public serialization failed")
	}
	printed := fmt.Sprintf("%v %+v %#v %s", value, value, value, data)
	if strings.Contains(printed, secretMarker) ||
		strings.Contains(printed, base64.StdEncoding.EncodeToString([]byte(secretMarker))) ||
		strings.Contains(printed, fmt.Sprintf("%#v", []byte(secretMarker))) {
		t.Fatalf("%T exposed private data", value)
	}
}

func TestHTTPRevokesPendingSignature(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	rt := new(countingTransport)
	c := guanchao.NewClient(guanchao.WithHTTP(guanchao.HTTPConfig{
		Source: "feed", Origin: "https://example.invalid", Transport: rt,
		Credentials: func(ctx context.Context, in guanchao.HTTPRequest) (http.Header, error) {
			close(started)
			<-release
			return testCredentials(ctx, in)
		},
	}))
	s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	registerRead(t, c, s, func(ctx context.Context) error {
		go func() {
			_, err := guanchao.DoHTTP(context.WithoutCancel(ctx), guanchao.HTTPRequest{
				Method: http.MethodGet, URL: "https://example.invalid/daily?code=000001", RequireAuth: true,
			})
			done <- err
		}()
		<-started
		return nil
	})
	_, err := guanchao.Query(context.Background(), c, sampleDaily, s, sampleRequest())
	close(release)
	if requestErr := <-done; err != nil || !errors.Is(requestErr, context.Canceled) || rt.requests.Load() != 0 {
		t.Fatal("a signature obtained after dispatch could still be used")
	}
}

func testCredentials(context.Context, guanchao.HTTPRequest) (http.Header, error) {
	return http.Header{"Authorization": {"Bearer " + secretMarker}}, nil
}

func TestHTTPNeverFollowsRedirects(t *testing.T) {
	var attempts, forwarded atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		forwarded.Add(1)
	}))
	defer other.Close()
	foreign := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secretMarker {
			t.Error("authentication missing at intended destination")
		}
		destination := foreign
		if r.URL.Query().Has("same") {
			destination = ""
		}
		w.Header().Set("Location", destination+"/next?signature="+secretMarker)
		w.WriteHeader(http.StatusTemporaryRedirect)
		fmt.Fprint(w, secretMarker)
	}))
	defer server.Close()

	for _, suffix := range []string{"", "?same=1"} {
		cfg := guanchao.HTTPConfig{Source: "feed", Origin: server.URL, Credentials: testCredentials,
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				attempts.Add(1)
				return server.Client().Transport.RoundTrip(r)
			}),
			Diagnose: func(event guanchao.HTTPDiagnostic) { assertRedacted(t, event) },
		}
		input := guanchao.HTTPRequest{URL: server.URL + "/" + secretMarker + suffix, Method: http.MethodGet, RequireAuth: true}
		resp, err := runHTTP(t, input, guanchao.WithHTTP(cfg))
		var detail *guanchao.HTTPError
		if !errors.Is(err, model.ErrProtocol) || !errors.As(err, &detail) || detail.StatusCode != 307 || len(resp.Body) != 0 {
			t.Fatal("redirect did not fail with a safe status")
		}
		assertRedacted(t, err)
		assertRedacted(t, detail)
	}
	if forwarded.Load() != 0 || attempts.Load() != 2 {
		t.Fatalf("redirects issued unexpected requests: attempts=%d, forwarded=%d", attempts.Load(), forwarded.Load())
	}
}

func TestHTTPRejectsUnboundTargetsBeforeCredentials(t *testing.T) {
	const origin = "https://example.invalid"
	used := 0
	config := guanchao.HTTPConfig{
		Source: "feed", Origin: origin,
		Credentials: func(context.Context, guanchao.HTTPRequest) (http.Header, error) {
			used++
			return nil, model.ErrUnauthorized
		},
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			used++
			return nil, model.ErrTransport
		}),
	}
	for _, tc := range []struct {
		origin, address string
	}{
		{origin, "https://example.invalid.other.invalid/read"},
		{origin, "https://example.invalid:8443/read"},
		{origin, "https://user:password@example.invalid/read"},
		{origin, "http://example.invalid/read"},
		{origin, "//example.invalid/read"},
		{origin, origin + "/read#fragment"},
		{origin + "/other", origin + "/read"},
		{origin + "?signature=" + secretMarker, origin + "/read"},
		{"https://user:password@example.invalid", origin + "/read"},
	} {
		cfg := config
		cfg.Origin = tc.origin
		req := guanchao.HTTPRequest{Method: http.MethodGet, URL: tc.address, RequireAuth: true}
		_, err := runHTTP(t, req, guanchao.WithHTTP(cfg))
		if !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal("destination was not rejected before credential loading")
		}
		assertRedacted(t, cfg)
		assertRedacted(t, err)
	}
	req := guanchao.HTTPRequest{Method: http.MethodGet, URL: origin + "/read", RequireAuth: true}
	duplicate := guanchao.WithHTTP(config)
	if _, err := runHTTP(t, req, duplicate, duplicate); !errors.Is(err, model.ErrInvalidRequest) {
		t.Error("conflicting configurations must not select an account by order")
	}
	for _, transport := range []http.RoundTripper{nil, (*http.Transport)(nil)} {
		config.Transport = transport
		if _, err := runHTTP(t, req, guanchao.WithHTTP(config)); !errors.Is(err, model.ErrInvalidRequest) {
			t.Error("missing transport should fail before loading credentials")
		}
	}
	if used != 0 {
		t.Fatal("unexpected credential use or network call")
	}
}

func TestHTTPDispatchScope(t *testing.T) {
	const origin = "https://example.invalid"
	in := guanchao.HTTPRequest{Method: http.MethodGet, URL: origin + "/daily", RequireAuth: true}
	var accesses atomic.Int32
	cfg := guanchao.HTTPConfig{
		Source: "feed", Origin: origin,
		Credentials: func(ctx context.Context, in guanchao.HTTPRequest) (http.Header, error) {
			accesses.Add(1)
			return testCredentials(ctx, in)
		},
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			accesses.Add(1)
			if r.Header.Get("Authorization") != "" {
				t.Error("public resource received credentials")
			}
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		}),
	}
	c := guanchao.NewClient(guanchao.WithHTTP(cfg))
	online := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	file := guanchao.Selection{Source: "feed", Method: model.MethodFile}
	unconfigured := guanchao.Selection{Source: "other", Method: model.MethodOnline}
	noAccess := func(ctx context.Context) error {
		if _, err := guanchao.DoHTTP(ctx, in); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal("dispatch leaked its source binding")
		}
		return nil
	}
	registerRead(t, c, file, noAccess)
	registerRead(t, c, unconfigured, noAccess)
	ctx := context.Background()
	noAccess(ctx)
	if _, err := guanchao.Query(ctx, c, sampleDaily, file, sampleRequest()); err != nil {
		t.Fatal(err)
	}
	var retained context.Context
	registerRead(t, c, online, func(ctx context.Context) error {
		retained = context.WithoutCancel(ctx)
		for _, nested := range []guanchao.Selection{file, unconfigured} {
			if _, err := guanchao.Query(ctx, c, sampleDaily, nested, sampleRequest()); err != nil {
				return err
			}
		}
		return nil
	})
	if _, err := guanchao.Query(ctx, c, sampleDaily, online, sampleRequest()); err != nil {
		t.Fatal(err)
	}
	noAccess(retained)
	if accesses.Load() != 0 {
		t.Fatal("offline or unconfigured provider used credentials or network")
	}
	in.RequireAuth = false
	if _, err := runHTTP(t, in, guanchao.WithHTTP(cfg)); err != nil || accesses.Load() != 1 {
		t.Fatal("public request should use transport only")
	}
}

type leakingBody struct {
	reader io.Reader
	closed bool
}

func (b *leakingBody) Read(p []byte) (int, error) { return b.reader.Read(p) }
func (b *leakingBody) Close() error               { b.closed = true; return nil }

func TestHTTPSafeFailureChain(t *testing.T) {
	const origin = "https://example.invalid"
	in := guanchao.HTTPRequest{Method: http.MethodPost, URL: origin + "/" + secretMarker + "?key=" + secretMarker,
		RequireAuth: true, Body: []byte(secretMarker)}
	assertRedacted(t, in)
	for _, tc := range []struct {
		name   string
		status int
		kind   model.ErrorKind
		stage  guanchao.HTTPStage
	}{
		{"missing", 0, model.ErrUnauthorized, guanchao.HTTPMissingCredentials},
		{"credentials", 0, model.ErrUnauthorized, guanchao.HTTPCredentials},
		{"host", 0, model.ErrUnauthorized, guanchao.HTTPCredentials},
		{"invalid header", 0, model.ErrUnauthorized, guanchao.HTTPCredentials},
		{"transport", 0, model.ErrTransport, guanchao.HTTPTransport},
		{"deadline", 0, model.ErrTimeout, guanchao.HTTPTransport},
		{"canceled", 0, model.ErrCanceled, guanchao.HTTPTransport},
		{"refused", 401, model.ErrUnauthorized, guanchao.HTTPStatus},
		{"refused and interrupted", 401, model.ErrUnauthorized, guanchao.HTTPRead},
		{"permissions", 403, model.ErrUnauthorized, guanchao.HTTPStatus},
		{"limited", 429, model.ErrRateLimited, guanchao.HTTPStatus},
		{"upstream", 502, model.ErrProtocol, guanchao.HTTPStatus},
		{"oversize", 200, model.ErrProtocol, guanchao.HTTPStatus},
		{"interrupted", 200, model.ErrTransport, guanchao.HTTPRead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cause := errors.New(secretMarker)
			switch tc.name {
			case "deadline", "refused and interrupted":
				cause = context.DeadlineExceeded
			case "canceled":
				cause = context.Canceled
			}
			raw := &url.Error{Op: secretMarker, URL: in.URL, Err: cause}
			var diagnostics []guanchao.HTTPDiagnostic
			body := &leakingBody{reader: strings.NewReader(secretMarker)}
			calls := 0
			cfg := guanchao.HTTPConfig{Source: "feed", Origin: origin,
				Credentials: testCredentials,
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					if tc.status == 0 {
						return nil, raw
					}
					return &http.Response{StatusCode: tc.status, Status: secretMarker, Body: body}, nil
				}),
				Diagnose: func(event guanchao.HTTPDiagnostic) { diagnostics = append(diagnostics, event) },
			}
			switch tc.name {
			case "missing":
				cfg.Credentials = nil
			case "credentials":
				cfg.Credentials = func(ctx context.Context, _ guanchao.HTTPRequest) (http.Header, error) {
					assertRedacted(t, ctx)
					return nil, raw
				}
			case "host", "invalid header":
				cfg.Credentials = func(context.Context, guanchao.HTTPRequest) (http.Header, error) {
					if tc.name == "host" {
						return http.Header{"Host": {"other.invalid"}}, nil
					}
					return http.Header{"Authorization": {"test\r\nHost: other.invalid"}}, nil
				}
			case "oversize":
				cfg.MaxResponseBytes = 5
			case "interrupted", "refused and interrupted":
				body.reader = io.MultiReader(body.reader, failingReader{raw})
			}
			resp, err := runHTTP(t, in, guanchao.WithHTTP(cfg))
			if !errors.Is(err, tc.kind) || len(diagnostics) != 1 {
				t.Fatal("unexpected classification or number of diagnostics")
			}
			var detail *guanchao.HTTPError
			event := diagnostics[0]
			if !errors.As(err, &detail) || detail.HTTPDiagnostic != event || event.Source != "feed" ||
				event.Stage != tc.stage || event.StatusCode != tc.status || event.Kind != tc.kind {
				t.Fatal("missing or inconsistent safe HTTP failure details")
			}
			if (tc.stage == guanchao.HTTPCredentials || tc.stage == guanchao.HTTPMissingCredentials) && calls != 0 {
				t.Error("authentication failure reached network")
			}
			if tc.status != 0 && !body.closed {
				t.Error("did not close response body")
			}
			if tc.status >= 400 && tc.stage == guanchao.HTTPStatus && string(resp.Body) != secretMarker {
				t.Error("adapter could not inspect business error")
			}
			if tc.status == 200 && len(resp.Body) != 0 {
				t.Error("returned a truncated response")
			}
			var exposed *url.Error
			if errors.As(err, &exposed) || errors.Is(err, raw) {
				t.Error("raw transport error was recoverable")
			}
			if (tc.name == "deadline" || tc.name == "canceled") && !errors.Is(err, cause) {
				t.Error("lost context cause")
			}
			for current := err; current != nil; current = errors.Unwrap(current) {
				assertRedacted(t, current)
			}
			assertRedacted(t, detail)
			assertRedacted(t, event)
			assertRedacted(t, resp)
		})
	}
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }
