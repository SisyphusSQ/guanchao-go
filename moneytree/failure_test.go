package moneytree_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestInvalidTicketNeverReachesCDN(t *testing.T) {
	valid := issue(file)
	for _, tc := range []struct{ name, from, to string }{
		{"scheme", "https:", "http:"},
		{"domain", cdn, cdn + ".example.invalid"},
		{"user", "https://", "https://user@"},
		{"wrong-file", file, last},
		{"escaped-path", "/origin/", "/%6frigin/"},
		{"fragment", "1700000000", "1700000000#report"},
		{"extra-param", "1700000000", "1700000000&forward=1"},
		{"missing-sign", strings.Repeat("a", 32), ""},
		{"invalid-time", "1700000000", "0"},
		{"duplicate-time", "1700000000", "1700000000&t=1700000000"},
		{"expired", `"expires_at":`, `"expires_at":-`},
		{"zero-lifetime", `"expires_in":600`, `"expires_in":0`},
		{"no-code", `"code":0,`, ""},
		{"bad-code", `"code":0`, `"code":"0"`},
		{"duplicate-code", `"code":0`, `"code":40301,"code":0`},
		{"bad-json", `"data":`, `"data"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := valid
			bad.Body = strings.Replace(valid.Body, tc.from, tc.to, 1)
			r := providertest.NewRecorder(time.Time{}, bad)
			_, err := stock.QueryDaily(context.Background(), client(t, moneytree.Config{Transport: r}), selection, request)
			if !errors.Is(err, model.ErrProtocol) || len(r.Calls()) != 1 {
				t.Fatal("bad signature or failed response followed", err)
			}
		})
	}
}

func TestRefusals(t *testing.T) {
	for _, tc := range []struct {
		status, code int
		want         error
	}{{400, 40001, model.ErrInvalidRequest}, {401, 40101, model.ErrUnauthorized}, {401, 40102, model.ErrUnauthorized},
		{403, 40301, model.ErrUnauthorized}, {403, 40302, model.ErrUnauthorized}, {403, 40303, model.ErrUnauthorized},
		{429, 42901, model.ErrRateLimited}, {500, 50000, model.ErrTransport}, {500, 50001, model.ErrProtocol}} {
		r := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: tc.status, Body: fmt.Sprintf(`{"code":%d,"message":"hidden-upstream"}`, tc.code)})
		result, err := stock.QueryDaily(context.Background(), client(t, moneytree.Config{Transport: r}), selection, request)
		var httpErr *guanchao.HTTPError
		var business *moneytree.BusinessError
		if !errors.Is(err, tc.want) || !errors.As(err, &business) || business.Code != tc.code || !errors.As(err, &httpErr) ||
			httpErr.StatusCode != tc.status || len(r.Calls()) != 1 || result.Result.Failures[0].Err.Kind != tc.want {
			t.Fatal(tc.code, err)
		}
		if strings.Contains(fmt.Sprintf("%v %+v", err, business), "hidden-upstream") {
			t.Fatal("upstream message exposed")
		}
	}
}

func TestNoRedirectRetryOrPartialTransfer(t *testing.T) {
	badTarget := providertest.Reply{Status: 302, Header: http.Header{"Location": {target(file)}}}
	partial := csv(row)
	partial.Status = 206
	for _, tc := range []struct {
		name    string
		replies []providertest.Reply
		want    error
	}{
		{"sign-redirect", []providertest.Reply{badTarget}, model.ErrProtocol},
		{"cdn-redirect", []providertest.Reply{issue(file), badTarget}, model.ErrProtocol},
		{"partial-content", []providertest.Reply{issue(file), partial}, model.ErrProtocol},
		{"html", []providertest.Reply{issue(file), reply("text/html", header+row)}, model.ErrProtocol},
		{"truncated", []providertest.Reply{issue(file), csv(row)}, model.ErrTransport},
		{"private-error", []providertest.Reply{issue(file), {Err: errors.New(target(file))}}, model.ErrTransport},
		{"unavailable", []providertest.Reply{issue(file), {Status: 503}}, model.ErrProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diags []guanchao.HTTPDiagnostic
			r := providertest.NewRecorder(time.Time{}, tc.replies...)
			cfg := moneytree.Config{
				Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
					resp, err := r.RoundTrip(req)
					if tc.name == "truncated" && len(r.Calls()) == 2 && resp != nil {
						resp.ContentLength++
					}
					return resp, err
				}),
				Diagnose: func(d guanchao.HTTPDiagnostic) { diags = append(diags, d) },
			}
			got, err := stock.QueryDaily(context.Background(), client(t, cfg), selection, request)
			if !errors.Is(err, tc.want) || len(r.Calls()) != len(tc.replies) || len(diags) != len(tc.replies) || got.Result.Completeness != model.Failed {
				t.Fatal("accepted or retried", err)
			}
			b, jsonErr := json.Marshal(got.Result)
			var loc *moneytree.Location
			if jsonErr != nil || !errors.As(err, &loc) {
				t.Fatal("missing failure")
			}
			if strings.Contains(fmt.Sprintf("%s %+v %#v %v", b, err, loc, diags), strings.Repeat("a", 32)) {
				t.Fatal("signature leaked")
			}
		})
	}
}

func TestSigningBudget(t *testing.T) {
	var replies []providertest.Reply
	for range 5 {
		replies = append(replies, issue(file), csv(row))
	}
	r := providertest.NewRecorder(time.Time{}, replies...)
	c := client(t, moneytree.Config{Transport: r})
	for range 5 {
		if _, err := stock.QueryDaily(context.Background(), c, selection, request); err != nil {
			t.Fatal(err)
		}
	}
	_, err := stock.QueryDaily(context.Background(), c, selection, request)
	var limit *moneytree.LimitError
	if !errors.Is(err, model.ErrRateLimited) || !errors.As(err, &limit) || limit.RetryAfter <= 0 || len(r.Calls()) != 10 {
		t.Fatal("local signing budget", err)
	}
}

func TestCanceledBetweenRequests(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := providertest.NewRecorder(time.Time{}, issue(file))
	c := client(t, moneytree.Config{Transport: r, Diagnose: func(d guanchao.HTTPDiagnostic) { cancel() }})
	_, err := stock.QueryDaily(ctx, c, selection, request)
	if !errors.Is(err, context.Canceled) || len(r.Calls()) != 1 {
		t.Fatal("canceled request followed", err)
	}
}
