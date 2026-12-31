package ashareapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const detailRequest = "notice?id=nos1001"
const detailHead = noticeHead + `"data":{"id":"nos1001","symbol":"sh600000","update_time":"2026-07-24 21:10:00",`

func TestNoticeDetail(t *testing.T) {
	const text = "自编保密文字"
	body := detailHead + `"text":"` + text + `","url":"https://example.invalid/file?sig=private"}}`
	c := fixtureAccount(t, ashareapi.NoticeDetails, accountReply{detailRequest, 200, body})
	entry := ashareapi.NoticeItem{Stock: newsSH, ID: "nos1001", RawUpdateTime: "2026-07-24 21:10:00"}
	q := entry.DetailQuery()
	q.ExpectedBytes = int64(len(text))
	r, err := guanchao.Query(t.Context(), c, ashareapi.NoticeDetailEndpoint(), newsSelection, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 1 || r.Failures[0].Object != "version" {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	s, err := v.Text()
	if err != nil || s != text || !v.HasLink || !v.IDEchoed || !v.StockEchoed || v.TextBytes != len(text) {
		t.Fatal(v, err)
	}
	b, err := json.Marshal(r)
	dump := string(b) + fmt.Sprintf("%+v %#v", v, r)
	if err != nil || strings.Contains(dump, text) || strings.Contains(dump, "private") {
		t.Fatal("输出中不应出现原文或签名")
	}
	// 复用已经有原文的变量回读另一条元数据不能把旧文带给新编号。
	old := v
	if err := json.Unmarshal([]byte(`{"ID":"nos2002"}`), &old); err != nil || old.ID != "nos2002" {
		t.Fatal(err)
	}
	if _, err := old.Text(); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal("复用变量后仍能读到旧正文")
	}
	old = v
	if err := json.Unmarshal([]byte(`{"ID":"nos2002","TextBytes":"bad"}`), &old); err == nil {
		t.Fatal("应拒绝错误类型")
	}
	if _, err := old.Text(); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal("回读失败后仍能读到旧正文")
	}
	var copy model.Result[ashareapi.NoticeDetail]
	if json.Unmarshal(b, &copy) != nil {
		t.Fatal("元数据无法回读")
	}
	if _, err := copy.Records[0].Value.Text(); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestNoticeDetailLimits(t *testing.T) {
	base := detailHead + `"text":"合成正文"}}`
	for _, tc := range []struct {
		name, body string
		want       error
		record     bool
	}{
		{"pdf", detailHead + `"text":null,"url":"https://example.invalid/report?sig=private"}}`, content.ErrUnavailable, true},
		{"wrong_id", strings.Replace(base, "nos1001", "nos1002", 1), model.ErrProtocol, false},
		{"revision", strings.Replace(base, "21:10", "21:15", 1), guanchao.ErrSnapshotChanged, false},
		{"unknown", noticeHead + `"data":{"data":[]}}`, model.ErrProtocol, false},
		{"login", detailHead + `"text":"<html>private</html>"}}`, content.ErrHTML, true},
		{"short", base, content.ErrInterrupted, true},
		{"bad byte", detailHead + `"text":"` + "\xff" + `"}}`, model.ErrParse, false},
		{"trial", strings.Replace(base, "standard", "trial", 1), model.ErrUnauthorized, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureAccount(t, ashareapi.NoticeDetails, accountReply{detailRequest, 200, tc.body})
			q := ashareapi.NoticeDetailQuery{Stock: newsSH, ID: "nos1001", RawUpdateTime: "2026-07-24 21:10:00", ExpectedBytes: 100}
			r, err := guanchao.Query(t.Context(), c, ashareapi.NoticeDetailEndpoint(), newsSelection, q)
			if !errors.Is(err, tc.want) || tc.record != (len(r.Records) == 1) || r.Empty() {
				t.Fatal(r, err)
			}
			if tc.record {
				v := r.Records[0].Value
				if _, err := v.Text(); !errors.Is(err, content.ErrUnavailable) || v.HasLink != (tc.name == "pdf") {
					t.Fatal(v, err)
				}
			}
		})
	}
}

func TestNoticeProductsSeparate(t *testing.T) {
	c := fixtureAccount(t, ashareapi.StockNotices)
	q := ashareapi.NoticeDetailQuery{Stock: newsSH, ID: "nos1001"}
	if _, err := guanchao.Query(t.Context(), c, ashareapi.NoticeDetailEndpoint(), newsSelection, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	c = fixtureAccount(t, ashareapi.NoticeDetails)
	if _, err := guanchao.Query(t.Context(), c, ashareapi.StockNoticeEndpoint(), newsSelection, ashareapi.StockNoticeQuery{Stock: newsSH, Limit: 1, MaxPages: 1}); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	q.ID = "https://example.invalid?sig=private"
	if _, err := guanchao.Query(t.Context(), c, ashareapi.NoticeDetailEndpoint(), newsSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}

func TestNoticeDetailEncoding(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"lone high", `a\uD800`, ""},
		{"lone low", `a\udc00`, ""},
		{"split pair", `\ud800a\udc00`, ""},
		{"valid", `\ud83d\udcdd\uFFFD�\\uD800`, `📝��\uD800`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := detailHead + `"text":"` + tc.raw + `","url":"https://example.invalid/file"}}`
			c := fixtureAccount(t, ashareapi.NoticeDetails, accountReply{detailRequest, 200, body})
			q := ashareapi.NoticeDetailQuery{Stock: newsSH, ID: "nos1001"}
			r, err := guanchao.Query(t.Context(), c, ashareapi.NoticeDetailEndpoint(), newsSelection, q)
			if len(r.Records) != 1 || !r.Records[0].Value.HasLink || r.Records[0].Value.ID != q.ID {
				t.Fatal("应保留索引与链接标记", err)
			}
			v := r.Records[0].Value
			text, readErr := v.Text()
			if tc.want == "" {
				if !errors.Is(err, content.ErrMediaType) || !errors.Is(readErr, content.ErrUnavailable) || v.TextBytes != 0 {
					t.Fatal("损坏的编码不应变成可读正文", err, readErr)
				}
			} else if readErr != nil || text != tc.want {
				t.Fatal("合法原文不得变更", readErr)
			}
		})
	}
}
