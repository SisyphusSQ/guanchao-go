package hscloud_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/hscloud"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var sel = gc.Selection{Source: hscloud.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

const use = gc.Server | gc.Scheduled

var stock = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}
var directory = hscloud.DirectoryRequest{Stock: stock, Dates: model.DateRange{Start: "2026-01-01", End: "2026-01-02"}, Page: 2, Size: 3, Type: "70"}
var reference = hscloud.Reference{Stock: stock, Table: "listed_1", URLID: "9123456789012345678"}

func material(k content.Kind) hscloud.DocumentRequest {
	r := content.Resource{Origin: content.Origin{Publisher: "自编", ID: content.ID{Namespace: hscloud.Source, Value: reference.URLID, Version: "approved-v2"},
		Published: model.Publication{Day: "2026-01-02", Zone: "Asia/Shanghai"}},
		Market: stock.Market, Part: "approved", Kind: k, AsOf: time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)}
	return hscloud.DocumentRequest{Reference: reference, Resource: r}
}

type transport struct {
	calls  int
	path   string
	status int
}

func (m *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	m.calls++
	if r.URL.Scheme != "https" || r.URL.Host != "open.hscloud.cn" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer example-key" {
		return nil, model.ErrUnauthorized
	}
	m.path = r.URL.RequestURI()
	return &http.Response{StatusCode: m.status, Body: io.NopCloser(strings.NewReader("controlled")), Header: http.Header{"Content-Type": {"application/x-fixture"}}}, nil
}

type row = map[string]string

func config(m *transport, rows ...row) hscloud.Config {
	return hscloud.Config{Grants: []hscloud.Grant{{Product: hscloud.Originals, Venue: stock.Venue}, {Product: hscloud.Texts, Venue: stock.Venue}, {Product: hscloud.Locations, Venue: stock.Venue}},
		Environments: use, Windows: []gc.HTTPWindow{{Period: time.Minute, Requests: 8}}, MaxResponseBytes: 1024, Token: gc.NewTokenSource(gc.AccessToken{Value: "example-key"}, nil), Transport: m,
		Authorize: func(_ context.Context, p hscloud.Product, ref hscloud.Reference, r *content.Resource) error {
			if p == hscloud.Originals && ref.Stock == stock && r == nil {
				return nil
			}
			if ref == reference && r != nil && r.Part == "approved" && r.Origin.ID.Version == "approved-v2" {
				return nil
			}
			return errors.New("private-account")
		},
		Decode: func(_ context.Context, _ hscloud.Product, r gc.HTTPResponse) ([]row, error) {
			if string(r.Body) != "controlled" || r.ContentType != "application/x-fixture" {
				return nil, model.ErrProtocol
			}
			return rows, nil
		}}
}

func client(t *testing.T, cfg hscloud.Config) *gc.Client {
	t.Helper()
	c, err := hscloud.NewClient(cfg, gc.WithEnvironment(use))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDirectory(t *testing.T) {
	good := row{"secu_code": stock.Code, "info_title": "自编", "info_publ_date": "2026-01-02", "info_type": "70",
		"file_type": "unknown", "url_id": reference.URLID, "tname": reference.Table, "pid": "001", "page_no": "2", "page_count": "3"}
	wrongStock := row{"secu_code": "600001", "info_publ_date": "2026-01-02", "info_type": "70"}
	wrongPage := row{"secu_code": stock.Code, "info_publ_date": "2026-01-01", "info_type": "70", "page_no": "3"}
	m := &transport{status: 200}
	c := client(t, config(m, wrongStock, good, wrongPage))
	r, err := gc.Query(t.Context(), c, hscloud.DirectoryEndpoint(), sel, directory)
	if !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 4 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	e := r.Records[0].Value
	if e.Row != 2 || e.Reference != reference || e.PID != "001" || e.Page != 2 || m.calls != 1 ||
		m.path != "/gildataastock/v1/astockinfo/as_stockannori?end_date=2026-01-02&info_type=70&page_count=3&page_no=2&secu_code=600000&start_date=2026-01-01" {
		t.Fatal(e, m)
	}
	good["url_id"] = "9.12e18"
	r, err = gc.Query(t.Context(), c, hscloud.DirectoryEndpoint(), sel, directory)
	if !errors.Is(err, model.ErrData) || len(r.Records) != 1 || r.Records[0].Value.Title != "自编" || r.Records[0].Value.URLID != "" {
		t.Fatal(r, err)
	}
	q := directory
	q.Size = 201
	if _, err = gc.Query(t.Context(), c, hscloud.DirectoryEndpoint(), sel, q); !errors.Is(err, model.ErrInvalidRequest) || m.calls != 2 {
		t.Fatal(err)
	}
	empty := client(t, config(m, []row{}...))
	r, err = gc.Query(t.Context(), empty, hscloud.DirectoryEndpoint(), sel, directory)
	if !errors.Is(err, model.ErrNotCovered) || r.Empty() || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}

func TestRegistration(t *testing.T) {
	m := &transport{status: 200}
	cfg := config(m)
	cfg.Decode = nil
	if _, err := hscloud.NewClient(cfg); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	cfg = config(m)
	cfg.Environments |= gc.Offline
	if _, err := hscloud.NewClient(cfg); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	cfg = config(m)
	cfg.Authorize = nil
	if _, err := hscloud.NewClient(cfg); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	cfg = config(m)
	cfg.Grants = cfg.Grants[:1]
	lacking := sel
	lacking.Use = ""
	if _, err := gc.Query(t.Context(), client(t, cfg), hscloud.DirectoryEndpoint(), lacking, directory); !errors.Is(err, model.ErrUnauthorized) || m.calls != 0 {
		t.Fatal(err, m.calls)
	}
	c := client(t, cfg)
	if _, err := gc.Query(t.Context(), c, hscloud.TextEndpoint(), sel, material(content.Transcript)); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := gc.Query(t.Context(), c, hscloud.LocationEndpoint(), sel, material(content.PDF)); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	q := directory
	q.Stock.Venue = model.VenueXSHE
	q.Stock.Code = "000001"
	if _, err := gc.Query(t.Context(), c, hscloud.DirectoryEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	cfg = config(m)
	cfg.Environments = gc.Server
	if _, err := gc.Query(t.Context(), client(t, cfg), hscloud.DirectoryEndpoint(), sel, directory); !errors.Is(err, model.ErrUnsupported) || m.calls != 0 {
		t.Fatal(err, m.calls)
	}
}

func TestStop(t *testing.T) {
	m := &transport{status: 200}
	cfg := config(m)
	cfg.Windows[0].Requests = 1
	cfg.Decode = func(context.Context, hscloud.Product, gc.HTTPResponse) ([]row, error) {
		return []row{{"content": "secret"}}, fmt.Errorf("private: %w", model.ErrRateLimited)
	}
	c := client(t, cfg)
	q := material(content.Transcript)
	q.Resource.Part = "not-approved"
	if _, err := gc.Query(t.Context(), c, hscloud.TextEndpoint(), sel, q); !errors.Is(err, model.ErrUnauthorized) || strings.Contains(err.Error(), "private") || m.calls != 0 {
		t.Fatal(err)
	}
	q = material(content.PDF)
	q.Resource.Origin.ID.Version = "v1"
	if _, err := gc.Query(t.Context(), c, hscloud.LocationEndpoint(), sel, q); !errors.Is(err, model.ErrUnauthorized) || m.calls != 0 {
		t.Fatal(err)
	}
	q.Resource.Origin.ID.Value = "another"
	if _, err := gc.Query(t.Context(), c, hscloud.LocationEndpoint(), sel, q); !errors.Is(err, model.ErrInvalidRequest) || m.calls != 0 {
		t.Fatal(err)
	}
	q = material(content.PDF)
	q.Resource.AsOf = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := gc.Query(t.Context(), c, hscloud.LocationEndpoint(), sel, q); !errors.Is(err, model.ErrNotCovered) || m.calls != 0 {
		t.Fatal(err)
	}
	if _, err := gc.Query(t.Context(), c, hscloud.DirectoryEndpoint(), sel, directory); !errors.Is(err, model.ErrRateLimited) || strings.Contains(err.Error(), "private") || m.calls != 1 {
		t.Fatal(err)
	}
	if _, err := gc.Query(t.Context(), c, hscloud.TextEndpoint(), sel, material(content.Transcript)); !errors.Is(err, model.ErrRateLimited) || m.calls != 1 {
		t.Fatal(err, m.calls)
	}
	m.status = 403
	if _, err := gc.Query(t.Context(), client(t, config(m)), hscloud.LocationEndpoint(), sel, material(content.PDF)); !errors.Is(err, model.ErrUnauthorized) || m.calls != 2 {
		t.Fatal(err, m.calls)
	}
}

func TestText(t *testing.T) {
	m := &transport{status: 200}
	q := material(content.Transcript)
	q.Resource.ExpectedBytes = 6
	r, err := gc.Query(t.Context(), client(t, config(m, row{"content": "secret"})), hscloud.TextEndpoint(), sel, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || m.path != "/gildataastock/v1/astockinfo/as_stockannoritxt?url_id="+reference.URLID {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if s, err := v.Read(); err != nil || s != "secret" {
		t.Fatal(err)
	}
	raw, err := json.Marshal(v)
	if err != nil || strings.Contains(string(raw)+fmt.Sprintf("%+v %#v", v, v), "secret") || json.Unmarshal(raw, &v) != nil {
		t.Fatal("正文外泄或元数据未能回读")
	}
	if _, err := v.Read(); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal(err)
	}
	for value, want := range map[string]error{"": content.ErrUnavailable, "short": content.ErrInterrupted, "<html>": content.ErrHTML} {
		r, err = gc.Query(t.Context(), client(t, config(m, row{"content": value})), hscloud.TextEndpoint(), sel, q)
		if !errors.Is(err, want) || len(r.Records) != 0 {
			t.Fatal(r, err)
		}
	}
}

func TestFile(t *testing.T) {
	const host = "https://files.example.invalid"
	m := &transport{status: 200}
	q := material(content.PDF)
	h := row{"download_url": host + "/one?sig=secret", "filelength": "100", "hashcode": "checked", "expirationtime": "active", "lastmodified": "checked"}
	c := client(t, config(m, h))
	r, err := gc.Query(t.Context(), c, hscloud.LocationEndpoint(), sel, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || m.calls != 1 || m.path != "/gildataastock/v1/astockinfo/as_stockannoriurl?tname=listed_1&url_id="+reference.URLID {
		t.Fatal(r, err, m)
	}
	l := r.Records[0].Value
	verify := func(f hscloud.File) bool {
		return f.Reference == reference && f.ExpirationTime == "active" && f.HashCode == "checked"
	}
	target, err := l.Target(q.Resource, host, verify)
	if err != nil || target.URL != h["download_url"] || target.RequireAuth {
		t.Fatal(err)
	}
	raw, err := json.Marshal(l)
	if err != nil || strings.Contains(string(raw)+fmt.Sprintf("%+v %#v", l, r), "secret") {
		t.Fatal("泄露签名")
	}
	rejected := func(link hscloud.Location, resource content.Resource, site string, check func(hscloud.File) bool) {
		t.Helper()
		if target, err := link.Target(resource, site, check); !errors.Is(err, model.ErrUnauthorized) || target.URL != "" {
			t.Fatal(err)
		}
	}
	wrong := q.Resource
	wrong.Part = "other"
	rejected(l, wrong, host, verify)
	wrong = q.Resource
	wrong.Origin.ID.Version = "v1"
	rejected(l, wrong, host, verify)
	rejected(l, q.Resource, "https://other.example.invalid", verify)
	rejected(l, q.Resource, host, nil)
	altered := l
	altered.LastModified = "later"
	rejected(altered, q.Resource, host, verify)
	if json.Unmarshal(raw, &l) != nil {
		t.Fatal("元数据回读失败")
	}
	rejected(l, q.Resource, host, verify)
	h["expirationtime"] = "expired"
	r, err = gc.Query(t.Context(), c, hscloud.LocationEndpoint(), sel, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 {
		t.Fatal(err)
	}
	rejected(r.Records[0].Value, q.Resource, host, verify)
	if m.calls != 2 {
		t.Fatal("额外请求", m.calls)
	}
}

func TestCallbackRestrictions(t *testing.T) {
	private := errors.New("private-account")
	reject := errors.Join(private, model.ErrUnauthorized, model.ErrRateLimited)
	for _, stage := range []string{"permit", "decode"} {
		t.Run(stage, func(t *testing.T) {
			m := &transport{status: 200}
			cfg := config(m)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			wantCalls := 1
			if stage == "permit" {
				wantCalls = 0
				cfg.Authorize = func(context.Context, hscloud.Product, hscloud.Reference, *content.Resource) error {
					cancel()
					return reject
				}
			}
			cfg.Decode = func(context.Context, hscloud.Product, gc.HTTPResponse) ([]row, error) {
				cancel()
				return []row{{"content": "private"}}, reject
			}
			r, err := gc.Query(ctx, client(t, cfg), hscloud.TextEndpoint(), sel, material(content.Transcript))
			if len(r.Records) != 0 || m.calls != wantCalls || !errors.Is(err, context.Canceled) ||
				!errors.Is(err, model.ErrUnauthorized) || !errors.Is(err, model.ErrRateLimited) || errors.Is(err, private) {
				t.Fatal(m.calls, r, err)
			}
		})
	}
}

func TestCanceledDecodeDoesNotDeliver(t *testing.T) {
	m := &transport{status: 200}
	cfg := config(m)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg.Decode = func(context.Context, hscloud.Product, gc.HTTPResponse) ([]row, error) {
		cancel()
		return []row{{"download_url": "https://example.invalid/signed"}}, nil
	}
	r, err := gc.Query(ctx, client(t, cfg), hscloud.LocationEndpoint(), sel, material(content.PDF))
	if m.calls != 1 || len(r.Records) != 0 || !errors.Is(err, context.Canceled) {
		t.Fatal(m.calls, r, err)
	}
}
