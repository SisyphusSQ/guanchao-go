package nbs_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(q *http.Request) (*http.Response, error) { return t(q) }

func feed(items ...string) string {
	return `<rss><channel><title>数据发布</title><link>https://www.stats.gov.cn/sj/zxfb/</link>` + strings.Join(items, "") + `</channel></rss>`
}

func item(id, title, when string) string {
	return fmt.Sprintf(`<item><channel>数据发布</channel><title>%[2]s</title><docId>%[1]s</docId>
 <link>https://www.stats.gov.cn/sj/zxfb/202501/t20250127_%[1]s.html</link>
 <pubDate>%[3]s</pubDate><pubTime>%[3]s</pubTime></item>`, id, title, when)
}

var selection = guanchao.Selection{Source: nbs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
var request = nbs.ReleaseQuery{Zone: "America/New_York"}

func query(t *testing.T, code int, body string) (model.Result[nbs.Report], error) {
	t.Helper()
	calls := 0
	tr := transport(func(q *http.Request) (*http.Response, error) {
		calls++
		if q.URL.String() != "https://www.stats.gov.cn/sj/zxfb/rss.xml" || q.Method != "GET" || calls != 1 {
			t.Fatal("意外访问")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := nbs.NewClient(nbs.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return guanchao.Query(t.Context(), c, nbs.ReleaseEndpoint(), selection, request)
}

func TestPublicationDay(t *testing.T) {
	pmi := item("1", "2025年1月中国采购经理指数运行情况", "2025-01-27 03:00:02")
	gdp := item("2", "2024年四季度和全年国内生产总值初步核算结果", "2025-01-20 09:30:00")
	r, err := query(t, 200, feed(pmi, gdp, pmi))
	if err != nil || len(r.Records) != 2 || r.Meta.Precision != model.PrecisionDate || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Kind != nbs.GDPPreliminary || a.Period.Start != "2024-10-01" || a.Period.End != "2024-12-31" {
		t.Fatal(a)
	}
	if b.Kind != nbs.PMI || b.Period.End != "2025-01-31" || b.Published.Day != "2025-01-27" || b.Published.At != nil || b.PubDate != "2025-01-27 03:00:02" || b.PubTime != b.PubDate || b.LocalDates.Start != "2025-01-26" || b.LocalDates.End != "2025-01-27" {
		t.Fatal(b)
	}
	if ok, err := b.Published.VisibleAt(time.Date(2025, 1, 27, 1, 0, 0, 0, time.UTC)); ok || !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(ok, err)
	}
}

func TestFailures(t *testing.T) {
	cpi := item("1", "2024年12月份居民消费价格同比持平", "2025-01-09 09:30:00")
	ppi := item("2", "2024年12月份工业生产者出厂价格同比下降", "2025-01-09 09:30:00")
	duplicate := strings.Replace(cpi, "居民消费价格", "工业生产者出厂价格", 1)
	other := item("3", "其他统计资料", "2025-01-09 09:30:00")
	r, err := query(t, 200, feed(cpi, ppi, duplicate, cpi, other))
	if !errors.Is(err, guanchao.ErrKeyConflict) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Kind != nbs.PPI {
		t.Fatal(r, err)
	}
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{403, "denied", model.ErrUnauthorized}, {429, "slow", model.ErrRateLimited},
		{200, "<rss>", model.ErrParse}, {200, feed(), model.ErrNotCovered},
		{200, feed(strings.Replace(cpi, "pubTime>2025-01-09", "pubTime>2025-01-10", 1)), model.ErrInvalidTime},
		{200, feed(strings.Replace(cpi, "www.stats.gov.cn", "example.com", 1)), model.ErrData},
	} {
		r, err := query(t, tc.status, tc.body)
		if !errors.Is(err, tc.want) || len(r.Records) > 0 || r.Empty() {
			t.Fatal(tc.want, err)
		}
	}
	if r, err := query(t, 200, feed(other)); err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
}

func TestNoRequest(t *testing.T) {
	c, err := nbs.NewClient(nbs.Config{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("不应联网"); return nil, nil })})
	if err != nil {
		t.Fatal(err)
	}
	wrong := selection
	wrong.Use = ""
	if _, err := guanchao.Query(t.Context(), c, nbs.ReleaseEndpoint(), wrong, request); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(t.Context(), c, nbs.ReleaseEndpoint(), selection, nbs.ReleaseQuery{Zone: "Local"}); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
}
