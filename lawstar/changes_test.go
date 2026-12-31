package lawstar_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	g "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/lawstar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/news"
)

const item = `{"lawId":"A","lawName":"示例文件","deptName":"示例机关","issuingNo":"文〔2026〕1号",
"delete":"否","timeliness":"尚未实施","releaseYearMonthDate":"2026-07-02","implementYearMonthDate":"2026-09-01",
"potencyLevel":[{"level1Id":"001","level1Name":"一级","level2Id":"001001","level2Name":"二级"}],
"abolitionBasis":[],"modifyBasis":[{"x":"secret"}],"historyLine":null,
"lawSourceContent":"secret","enclosure":[{"fileUrl":"https://example.org/?k=secret"}],"downwordurl":"secret"}`

func instant(s string) model.Instant {
	v, err := model.ParseInstant(s)
	if err != nil {
		panic(err)
	}
	return v
}

func second() string { return strings.Replace(item, `"A"`, `"B"`, 1) }

func page(n, total int, rows ...string) lawstar.Page {
	raw := fmt.Sprintf(`{"code":"200","data":{"page":%d,"count":%d,"pageSize":2,"totalPage":%d,"lawdata":[%s]}}`, n, total, (total+1)/2, strings.Join(rows, ","))
	return lawstar.Page{Batch: "batch1", HTTPStatus: 200, Collected: instant(fmt.Sprintf("2026-07-02T12:%02d:00+08:00", n)), Body: strings.NewReader(raw)}
}

func TestReadChanges(t *testing.T) {
	a := page(1, 3, item, second())
	if strings.Contains(fmt.Sprintf("%+v %#v", a, a), "secret") {
		t.Fatal("输入流出现在日志中")
	}
	b := page(2, 3, strings.ReplaceAll(strings.Replace(item, `"A"`, `"C"`, 1), `"否"`, `"是"`))
	r, err := lawstar.ReadChanges([]lawstar.Page{a, b})
	if err != nil || len(r.Records) != 3 || r.Meta.Method != model.MethodFile ||
		*r.Meta.Collected != b.Collected || *r.Records[0].Meta.Collected != a.Collected {
		t.Fatal(r, err)
	}
	v := r.Records[2].Value
	if v.LawID != "C" || v.Page != 2 || v.Row != 1 || v.Published != "2026-07-02" || v.Effective != "2026-09-01" ||
		v.Delete != "是" || v.Timeliness != "尚未实施" || v.Levels[0].Level1ID != "001" ||
		*v.AbolitionCount != 0 || *v.AmendmentCount != 1 || v.HistoryCount != nil {
		t.Fatal(v)
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "secret") || strings.Contains(string(data), "https://") {
		t.Fatal("泄露原文或附件", err)
	}
	q, err := lawstar.ReadChanges([]lawstar.Page{page(1, 0)})
	if !errors.Is(err, model.ErrNotCovered) || q.Empty() {
		t.Fatal(q, err)
	}
}

type noRead struct{}

func (noRead) Read([]byte) (int, error) { panic("停止后仍取后续页") }

func TestStopsAndRetains(t *testing.T) {
	c := strings.Replace(item, `"A"`, `"C"`, 1)
	for _, v := range []struct {
		name string
		edit func(*lawstar.Page)
		want error
		rows int
	}{
		{"denied", func(p *lawstar.Page) { p.HTTPStatus = 403; p.Body = noRead{} }, model.ErrUnauthorized, 2},
		{"expired", func(p *lawstar.Page) { p.Body = strings.NewReader(`{"code":"401","msg":"secret"}`) }, model.ErrUnauthorized, 2},
		{"limited", func(p *lawstar.Page) { p.HTTPStatus = 429; p.Body = noRead{} }, model.ErrRateLimited, 2},
		{"login", func(p *lawstar.Page) { p.Body = strings.NewReader(`{"code":200,"data":{"Authorization":"secret"}}`) }, model.ErrParse, 2},
		{"short", func(p *lawstar.Page) { *p = page(2, 3) }, g.ErrTruncated, 2},
		{"reset", func(p *lawstar.Page) {
			*p = page(1, 3, c, second())
			p.Collected = instant("2026-07-02T12:02:00+08:00")
		}, g.ErrTruncated, 2},
		{"count", func(p *lawstar.Page) { *p = page(2, 4, c, item) }, g.ErrSnapshotChanged, 2},
		{"batch", func(p *lawstar.Page) { p.Batch = "batch2"; p.Body = noRead{} }, g.ErrSnapshotChanged, 2},
		{"clock", func(p *lawstar.Page) { p.Collected = instant("2026-07-02T12:00:00+08:00"); p.Body = noRead{} }, model.ErrInvalidTime, 2},
		{"duplicate", func(p *lawstar.Page) { *p = page(2, 3, strings.Replace(item, "示例机关", "其他机关", 1)) }, g.ErrKeyConflict, 1},
		{"json", func(p *lawstar.Page) { *p = page(2, 3, strings.Replace(c, `"C"`, `"C","lawId":"B"`, 1)) }, model.ErrParse, 2},
	} {
		t.Run(v.name, func(t *testing.T) {
			b := page(2, 3, c)
			v.edit(&b)
			extra := page(3, 5, c)
			extra.Body = noRead{}
			r, err := lawstar.ReadChanges([]lawstar.Page{page(1, 3, item, second()), b, extra})
			if !errors.Is(err, v.want) || !errors.Is(err, model.ErrPartial) || len(r.Records) != v.rows || strings.Contains(err.Error(), "secret") {
				t.Fatal(r, err)
			}
			if v.want == g.ErrKeyConflict && r.Records[0].Value.LawID != "B" {
				t.Fatal("冲突覆盖")
			}
		})
	}
	r, err := lawstar.ReadChanges([]lawstar.Page{page(1, 3, item, second())})
	if !errors.Is(err, g.ErrTruncated) || !errors.Is(err, model.ErrPartial) || r.Failures[0].Object != "page.2" {
		t.Fatal(r, err)
	}
}

func TestFields(t *testing.T) {
	for _, tc := range []struct {
		field, value string
		want         error
		rows         int
	}{
		{"2026-07-02", "2026-02-29", model.ErrInvalidTime, 1},
		{"2026-09-01", "", model.ErrNotCovered, 2},
		{"文〔2026〕1号", "", model.ErrNotCovered, 2},
		{`[{"level1Id":"001","level1Name":"一级","level2Id":"001001","level2Name":"二级"}]`, `[{}]`, model.ErrNotCovered, 2},
		{"2026-07-02", "2026-07-03", model.ErrTimeUncertain, 2},
	} {
		p := page(1, 2, strings.Replace(item, tc.field, tc.value, 1), second())
		r, e := lawstar.ReadChanges([]lawstar.Page{p})
		if !errors.Is(e, tc.want) || len(r.Records) != tc.rows {
			t.Errorf("field=%s rows=%d err=%v", tc.field, len(r.Records), e)
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckReference(t *testing.T) {
	r, err := lawstar.ReadChanges([]lawstar.Page{page(1, 1, item)})
	if err != nil {
		t.Fatal(err)
	}
	v := r.Records[0].Value
	id := content.ID{Namespace: "official", Value: "Doc", Version: "v1"}
	link := lawstar.Reference{Batch: "batch1", LawID: "A", Official: id}
	origin := content.Origin{ID: id, Publisher: "官方发布", URL: "https://example.org/doc", Published: model.Publication{Day: v.Published, Zone: "Asia/Shanghai"}}
	reg := news.Regulation{Authority: v.Department, Category: "目录", Number: v.Number, Effective: v.Effective, FirstCollected: instant("2026-07-02T12:00:00+08:00")}
	e := news.Entry{Origin: origin, Title: v.Title, Action: news.Release, Regulation: &reg}
	at := instant("2026-07-03T00:00:00+08:00").Time()
	if err = v.CheckReference(link, e, at); err != nil {
		t.Fatal(err)
	}
	if err = v.CheckReference(link, e, at.Add(-time.Hour)); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(*lawstar.Change, *news.Entry)
		want error
	}{
		{"version", func(_ *lawstar.Change, x *news.Entry) { x.Origin.ID.Version = "v2" }, g.ErrKeyConflict},
		{"batch", func(x *lawstar.Change, _ *news.Entry) { x.Batch = "batch2" }, g.ErrKeyConflict},
		{"effective", func(x *lawstar.Change, _ *news.Entry) { x.Effective = x.Published }, g.ErrKeyConflict},
		{"number", func(x *lawstar.Change, _ *news.Entry) { x.Number = "" }, model.ErrNotCovered},
		{"receipt", func(x *lawstar.Change, _ *news.Entry) { x.Collected = instant("2026-07-04T00:00:00+08:00") }, model.ErrNotCovered},
		{"official", func(_ *lawstar.Change, x *news.Entry) {
			x.Regulation.FirstCollected = instant("2026-07-04T00:00:00+08:00")
		}, model.ErrNotCovered},
		{"source", func(_ *lawstar.Change, x *news.Entry) { x.Origin.URL = "https://example.org/?secret=abc" }, model.ErrInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cur, copyEntry, copyReg := v, e, reg
			copyEntry.Regulation = &copyReg
			tc.edit(&cur, &copyEntry)
			if err := cur.CheckReference(link, copyEntry, at); !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}
