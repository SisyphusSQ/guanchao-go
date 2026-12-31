package sfc_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sfc"
)

const feed = "https://www.sfc.hk/TC/RSS-Feeds/Circulars"
const published = "Wed, 01 Oct 2025 09:30:00 +0800"
const earlier = "Tue, 30 Sep 2025 14:55:00 +0800"

var sel = gc.Selection{Source: sfc.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func channel(items ...string) string {
	return `<?xml version="1.0" encoding="utf-8"?><rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom"><channel><atom:link href="` + feed + `"/><link>` + feed + `</link><language>TC</language>` + strings.Join(items, "") + `</channel></rss>`
}

func row(id, ts string) string {
	return fmt.Sprintf(`<item><title>自编 &amp; 标题</title><guid isPermaLink="false">%[1]s</guid><link>https://apps.sfc.hk/edistributionWeb/gateway/TC/circular/doc?refNo=%[1]s</link><pubDate>%[2]s</pubDate></item>`, id, ts)
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func query(t *testing.T, status int, body string) (model.Result[sfc.Circular], error) {
	t.Helper()
	calls := 0
	cfg := sfc.Config{TermsConfirmed: true, Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls != 1 || r.Method != http.MethodGet || r.URL.String() != feed || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("非预期请求")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/xml; charset=UTF-8"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	c, err := sfc.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	r, err := gc.Query(t.Context(), c, sfc.CircularEndpoint(), sel, sfc.Query{})
	if calls != 1 {
		t.Fatal(calls)
	}
	return r, err
}

func TestAccess(t *testing.T) {
	cfg := sfc.Config{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("未授权发出请求"); return nil, nil })}
	if _, err := sfc.NewClient(cfg); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	cfg.TermsConfirmed = true
	for _, tc := range []struct {
		env  gc.Environment
		use  admission.Use
		want error
	}{
		{gc.Server, "", model.ErrUnauthorized}, {gc.Server | gc.Offline, admission.PersonalResearch, model.ErrUnsupported},
	} {
		c, err := sfc.NewClient(cfg, gc.WithEnvironment(tc.env))
		if err != nil {
			t.Fatal(err)
		}
		s := sel
		s.Use = tc.use
		if _, err := gc.Query(t.Context(), c, sfc.CircularEndpoint(), s, sfc.Query{}); !errors.Is(err, tc.want) {
			t.Fatal(err)
		}
	}
	for code, want := range map[int]error{403: model.ErrUnauthorized, 429: model.ErrRateLimited} {
		r, err := query(t, code, channel(row("a", published)))
		if !errors.Is(err, want) || len(r.Records) != 0 || r.Empty() {
			t.Fatal(err)
		}
	}
}

func TestCirculars(t *testing.T) {
	a := strings.Replace(row("A", published), "circular/doc", "circular/intermediaries/supervision/doc", 1)
	r, err := query(t, 200, "\xef\xbb\xbf"+channel(row("B", published), a, row("C", earlier)))
	if err != nil || len(r.Records) != 3 || r.Meta.Collected == nil || r.Meta.Coverage.Market != "HK" || r.Meta.Delay != nil {
		t.Fatal(r, err)
	}
	v := r.Records[1].Value
	if v.Reference != "A" || v.PubDate != published || v.Title != "自编 & 标题" || v.Published.String() != "2025-10-01T09:30:00+08:00" ||
		v.Copyright != sfc.Copyright || v.Category != "通函" || r.Records[0].Value.Reference != "C" {
		t.Fatal(v)
	}
	at := v.Published.Time()
	window := model.TimeRange{Start: at, End: at.Add(time.Second)}
	if !window.Contains(at) || window.Contains(at.Add(-time.Nanosecond)) || window.Contains(window.End) {
		t.Fatal(window)
	}
}

func TestInvalidWindow(t *testing.T) {
	a, b := row("A", published), row("B", earlier)
	for _, tc := range []struct {
		body string
		want error
		n    int
	}{
		{channel(), model.ErrNotCovered, 0},
		{channel(a) + "<rss/>", model.ErrProtocol, 0},
		{strings.Replace(channel(a), feed, "https://other.example.invalid/", 2), model.ErrProtocol, 0},
		{strings.TrimSuffix(channel(a), "</rss>"), model.ErrParse, 0},
		{channel(a, a, b), gc.ErrKeyConflict, 1},
		{channel(strings.Replace(a, "refNo=A", "refNo=Z", 1), b), gc.ErrKeyConflict, 1},
		{channel(strings.Replace(a, "apps.sfc.hk", "other.example.invalid", 1), b), model.ErrData, 1},
		{channel(strings.Replace(a, "</title>", "</title><title>conflict</title>", 1), b), model.ErrData, 1},
		{channel(strings.Replace(a, "+0800", "-0000", 1), b), model.ErrInvalidTime, 1},
	} {
		r, err := query(t, 200, tc.body)
		if r.Empty() || !errors.Is(err, tc.want) || len(r.Records) != tc.n || tc.n > 0 && (!errors.Is(err, model.ErrPartial) || r.Records[0].Value.Reference != "B") {
			t.Fatal(r, err)
		}
	}
}

func TestChanges(t *testing.T) {
	a, b, c := row("A", earlier), row("B", published), row("C", published)
	read := func(items ...string) model.Result[sfc.Circular] {
		r, err := query(t, 200, channel(items...))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	old := read(a, b)
	if result, err := sfc.Changes(old, old); err != nil || !result.Empty() {
		t.Fatal(err)
	}
	current := read(c, strings.Replace(b, "标题", "变动", 1))
	diff, err := sfc.Changes(old, current)
	if err != nil || len(diff.Records) != 2 || diff.Records[0].Value.Previous == nil || diff.Records[0].Value.Previous.Title != old.Records[1].Value.Title || diff.Records[1].Value.Previous != nil {
		t.Fatal(diff, err)
	}
	// 同一秒消失的编号不能视为自然滚出。新增项仍可查看。
	gap, err := sfc.Changes(current, read(c, row("D", published)))
	if !errors.Is(err, gc.ErrSnapshotChanged) || !errors.Is(err, model.ErrPartial) || len(gap.Records) != 1 {
		t.Fatal(gap, err)
	}
	gap, err = sfc.Changes(old, read(c))
	if !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrPartial) || len(gap.Records) != 1 {
		t.Fatal(gap, err)
	}
	if _, err = sfc.Changes(current, old); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
	current.Records = current.Records[:1]
	if _, err = sfc.Changes(old, current); !errors.Is(err, gc.ErrTruncated) {
		t.Fatal(err)
	}
}
