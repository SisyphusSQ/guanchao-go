package fed_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/fed"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func read(t *testing.T, status int, body string) (model.Result[fed.Release], error) {
	t.Helper()
	count := 0
	tr := transport(func(r *http.Request) (*http.Response, error) {
		count++
		if r.Method != "GET" || r.URL.String() != "https://www.federalreserve.gov/feeds/press_all.xml" || r.Header.Get("Authorization") != "" {
			t.Fatal("请求超出公开订阅")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/xml"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := fed.NewClient(fed.Config{Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	sel := gc.Selection{Source: fed.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := gc.Query(t.Context(), c, fed.PressEndpoint(), sel, fed.Query{})
	if count != 1 {
		t.Fatal("发送次数", count)
	}
	return r, err
}

const (
	open      = "<rss><channel>"
	closeFeed = "</channel></rss>"
	when      = "Wed, 13 Nov 2024 21:15:00 GMT"
)

func item(id, at string) string {
	return "<item><guid>" + id + "</guid><category>Policy</category><title>Notice &amp; index</title>" +
		"<link>https://www.federalreserve.gov/newsevents/pressreleases/test" + id + ".htm</link><pubDate>" + at +
		"</pubDate><description>private-text</description></item>"
}

func TestPressWindow(t *testing.T) {
	r, err := read(t, 200, open+item("B", when)+item("Z", "Sun, 3 Nov 2024 15:45:00 GMT")+item("A", when)+closeFeed)
	if err != nil || len(r.Records) != 3 || r.Meta.Precision != model.PrecisionSecond || r.Meta.Collected == nil {
		t.Fatal(err, r)
	}
	v := r.Records[1].Value
	if v.Published.String() != "2024-11-13T21:15:00Z" || v.PubDate != when || v.Category != "Policy" || v.Title != "Notice & index" {
		t.Fatal(v)
	}
	b, err := json.Marshal(r)
	if err != nil || strings.Contains(string(b), "private-text") {
		t.Fatal("非公开索引字段", err)
	}
	p, err := fed.Page(r, 2, "")
	if err != nil || p.Next == "" || len(p.Result.Records) != 2 || p.Result.Records[0].Value.GUID != "Z" || p.Result.Records[1].Value.GUID != "A" {
		t.Fatal(p, err)
	}
	end, err := fed.Page(r, 2, p.Next)
	if err != nil || end.Next != "" || len(end.Result.Records) != 1 || end.Result.Records[0].Value.GUID != "B" {
		t.Fatal(end, err)
	}
	other := r
	at, _ := model.ParseInstant("2024-11-15T12:00:00Z")
	other.Meta.Collected = &at
	if _, err := fed.Page(other, 2, p.Next); !errors.Is(err, gc.ErrCursor) {
		t.Fatal(err)
	}
	r.Records[2].Value.Title = "changed"
	if _, err := fed.Page(r, 2, p.Next); !errors.Is(err, gc.ErrCursor) {
		t.Fatal(err)
	}
}

func TestUnusableRows(t *testing.T) {
	bad := item("B", when)
	body := open + item("A", when) + bad + bad + item("C", "Wed, 13 Nov 2024 21:15:00 XYZ") +
		strings.Replace(item("D", when), ".htm", ".htm?sig=private-signature", 1) +
		strings.Replace(item("E", when), "<category>Policy</category>", "", 1) + closeFeed
	r, err := read(t, 200, body)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrInvalidTime) ||
		len(r.Records) != 1 || r.Records[0].Value.GUID != "A" || len(r.Failures) != 5 {
		t.Fatal(r, err)
	}
	if _, err := fed.Page(r, 1, ""); !errors.Is(err, model.ErrPartial) {
		t.Fatal(err)
	}
	b, err := json.Marshal(r)
	if err != nil || strings.Contains(string(b), "private") {
		t.Fatal("错误回显了受限内容", err)
	}
}

func TestNoWindow(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{200, open + closeFeed, model.ErrNotCovered},
		{200, open + item("A", when), model.ErrParse},
		{200, "<rss><channel/><channel/></rss>", model.ErrProtocol},
		{403, "", model.ErrUnauthorized},
		{429, "", model.ErrRateLimited},
	} {
		r, err := read(t, tc.status, tc.body)
		if !errors.Is(err, tc.want) || r.Empty() {
			t.Fatal(tc.status, r, err)
		}
	}
}
