package nbs_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs"
)

func readNews(t *testing.T, body string, want error) model.Result[nbs.Bulletin] {
	t.Helper()
	tr := transport(func(q *http.Request) (*http.Response, error) {
		if q.URL.String() != "https://www.stats.gov.cn/sj/zxfb/rss.xml" {
			t.Fatal("意外访问")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := nbs.NewClient(nbs.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	r, err := guanchao.Query(t.Context(), c, nbs.NewsEndpoint(), selection, nbs.NewsQuery{})
	if !errors.Is(err, want) {
		t.Fatal(err, want)
	}
	return r
}

func TestStatisticalNews(t *testing.T) {
	a := item("11", "统计新闻甲", "2025-01-29 03:00:02")
	b := item("12", "统计新闻乙", "2025-01-29 03:00:02")
	own := strings.Replace(a, "</item>", "<source>国家统计局</source><description>非索引摘要</description><content>非索引内容</content></item>", 1)
	other := strings.Replace(b, "</item>", "<source>转载</source></item>", 1)
	r := readNews(t, feed(own, other, own), nil)
	if len(r.Records) != 1 || r.Meta.Collected == nil || r.Meta.Precision != model.PrecisionDate {
		t.Fatal(r)
	}
	v := r.Records[0].Value
	if v.Published.Day != "2025-01-29" || v.Published.At != nil || v.Published.Zone != "Asia/Shanghai" ||
		v.Channel != "数据发布" || v.ID != "11" || v.Source != "国家统计局" || v.Title != "统计新闻甲" ||
		!strings.HasSuffix(v.Link, "_11.html") || v.PubTime != "2025-01-29 03:00:02" {
		t.Fatal(v)
	}
	data, err := json.Marshal(r)
	if err != nil || bytes.Contains(data, []byte("非索引")) || bytes.Contains(data, []byte("统计新闻乙")) {
		t.Fatal("输出包含其他来源或非索引字段", err)
	}
	if !readNews(t, feed(other), nil).Empty() {
		t.Fatal("纯转载应得到空集")
	}
	readNews(t, feed(), model.ErrNotCovered)
	readNews(t, feed(strings.Replace(a, "_11.html", "_12.html", 1)), model.ErrData)
	readNews(t, feed(strings.Replace(a, "数据发布", "其他", 1)), model.ErrProtocol)
	r = readNews(t, feed(a, b, strings.Replace(a, "甲", "丙", 1), a), guanchao.ErrKeyConflict)
	if len(r.Records) != 1 || r.Records[0].Value.ID != "12" || !errors.Is(r.Err(), model.ErrPartial) {
		t.Fatal(r)
	}
	if _, err := nbs.NewsChanges(t.Context(), r, nbs.NewsCheckpoint{}, 1); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
}

func TestNewsCheckpoint(t *testing.T) {
	a := item("1", "测试甲", "2025-01-28 10:00:00")
	b := item("2", "测试乙", "2025-01-29 03:00:00")
	c := item("3", "测试丙", "2025-01-29 03:00:00")
	d := item("4", "测试丁", "2025-01-30 03:00:00")
	ctx := t.Context()
	r := readNews(t, feed(c, b, a), nil)
	p, err := nbs.NewsChanges(ctx, r, nbs.NewsCheckpoint{}, 2)
	if err != nil || !p.More || len(p.Result.Records) != 2 || p.Result.Records[1].Value.ID != "2" {
		t.Fatal(p, err)
	}
	raw, err := p.Checkpoint.MarshalBinary()
	if err != nil || bytes.Contains(raw, []byte("测试")) || bytes.Contains(raw, []byte(".html")) {
		t.Fatal("续点泄露", err)
	}
	saved, err := nbs.ParseNewsCheckpoint(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw[0] ^= 1
	if _, err := nbs.ParseNewsCheckpoint(raw); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
	again := r
	later, err := model.ParseInstant(r.Meta.Collected.Time().Add(time.Minute).Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	again.Meta.Collected = &later
	p, err = nbs.NewsChanges(ctx, again, saved, 2)
	if !errors.Is(err, guanchao.ErrSnapshotChanged) {
		t.Fatal("同内容的新采集不能替换分页输入", err)
	}
	another := readNews(t, feed(d, c, b, a), nil)
	another.Meta.Collected = r.Meta.Collected
	p, err = nbs.NewsChanges(ctx, another, p.Checkpoint, 2)
	if !errors.Is(err, guanchao.ErrSnapshotChanged) {
		t.Fatal(p, err)
	}
	p, err = nbs.NewsChanges(ctx, r, p.Checkpoint, 2)
	if err != nil || p.More || len(p.Result.Records) != 1 || p.Result.Records[0].Value.ID != "3" {
		t.Fatal(p, err)
	}
	p, err = nbs.NewsChanges(ctx, r, p.Checkpoint, 2)
	if err != nil || !p.Result.Empty() {
		t.Fatal(p, err)
	}

	// 首日前旧项自然滚出，在交叠区内补发的同日小编号仍可被发现。
	e := item("0", "补发", "2025-01-29 03:00:00")
	r2 := readNews(t, feed(b, c, d, e), nil)
	p, err = nbs.NewsChanges(ctx, r2, p.Checkpoint, 1)
	if err != nil || !p.More || len(p.Result.Records) != 1 || p.Result.Records[0].Value.ID != "0" {
		t.Fatal(p, err)
	}
	p, err = nbs.NewsChanges(ctx, r2, p.Checkpoint, 1)
	if err != nil || p.More || len(p.Result.Records) != 1 || p.Result.Records[0].Value.ID != "4" {
		t.Fatal(p, err)
	}
	if _, err := nbs.NewsChanges(ctx, r, p.Checkpoint, 2); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
	for _, bad := range []string{
		feed(a, b, c, d, e), // 窗口倒退
		feed(b, c, e),       // 尾部消失
		feed(b, d, e),       // 中间缺项
		feed(item("5", "另一期", "2025-02-03 03:00:00")), // 完全脱节
	} {
		p, err = nbs.NewsChanges(ctx, readNews(t, bad, nil), p.Checkpoint, 1)
		if !errors.Is(err, guanchao.ErrTruncated) {
			t.Fatal(p, err)
		}
	}
	changed := strings.Replace(b, "乙", "已修订", 1)
	p, err = nbs.NewsChanges(ctx, readNews(t, feed(changed, c, d, e), nil), p.Checkpoint, 1)
	if !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(p, err)
	}
	p, err = nbs.NewsChanges(ctx, r2, p.Checkpoint, 1)
	if err != nil || !p.Result.Empty() {
		t.Fatal(p, err)
	}
}
