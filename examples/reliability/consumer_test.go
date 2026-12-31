// Package reliability_test 仅作为独立消费工程使用。不访问外部服务、不读真实凭据，不给 SDK 增加依赖。
package reliability_test

import (
	"context"
	"net/http"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const source = "loopback"
const marker = "synthetic-auth-marker"
const next = "synthetic-cursor-marker"

var selection = gc.Selection{Source: source, Method: model.MethodOnline}
var scope = gc.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Granularity: "day"}
var endpoint = gc.NewEndpoint[int, string]("control.read", func(int) (gc.Scope, error) { return scope, nil })
var plan = gc.Pagination[int, string]{Key: func(row string) string { return row }}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type feed struct{ source, origin string }

func (f feed) FetchPage(ctx context.Context, pages int, cursor string) (gc.Page[string], error) {
	var page gc.Page[string]
	target := f.origin + "/first"
	if cursor != "" {
		if cursor != next || pages != 2 {
			return page, gc.ErrCursor
		}
		target = f.origin + "/second"
	}
	r, err := gc.DoHTTP(ctx, gc.HTTPRequest{Method: "GET", URL: target, RequireAuth: true, Repeatable: true})
	if err != nil {
		return page, err
	}
	if pages == 2 && cursor == "" {
		page.Next = next
	}
	page.Info.Snapshot = "stable"
	page.Result = model.Result[string]{Meta: model.Provenance{
		Source: f.source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN},
	}, Completeness: model.Complete, Records: []model.Record[string]{{Value: string(r.Body)}}}
	return page, nil
}

func auth(context.Context, gc.HTTPRequest) (http.Header, error) {
	return http.Header{"Authorization": {"Bearer " + marker}}, nil
}

func client(t testing.TB, cfg gc.HTTPConfig) *gc.Client {
	t.Helper()
	if cfg.Source == "" {
		cfg.Source = source
	}
	if cfg.Origin == "" {
		cfg.Origin = "https://test.invalid"
	}
	if cfg.Credentials == nil {
		cfg.Credentials = auth
	}
	env := gc.Server | gc.Scheduled
	c := gc.NewClient(gc.WithHTTP(cfg), gc.WithEnvironment(env))
	if err := gc.RegisterFor(c, endpoint, cfg.Source, model.MethodOnline, []gc.Scope{scope}, feed{cfg.Source, cfg.Origin}, env); err != nil {
		t.Fatal(err)
	}
	return c
}

func query(ctx context.Context, c *gc.Client) error {
	_, err := gc.Query(ctx, c, endpoint, selection, 1)
	return err
}
