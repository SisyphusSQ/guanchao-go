package meoz_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	qaCols  = `"symbol","event_date","qa_id","question_time","answer_time","revision_no","version_ambiguous"`
	qaTexts = `"symbol","event_date","qa_id","question_time","question","answer_time","answer","revision_no","version_ambiguous"`
	qaRow   = `["000001","20260724","002288573137116577792","2026-07-22 11:30:00","2026-07-24 09:10:00",1,false]`
	qaFull  = `["000001","20260724","002288573137116577792","2026-07-22 11:30:00","合成问题","2026-07-24 09:10:00","合成回答",1,false]`
)

func qaRequest() meoz.QAQuery {
	return meoz.QAQuery{HistoryQuery: announceQuery, ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Code: "000001", Asset: "stock"}}
}

func TestQASymbolDatesAndID(t *testing.T) {
	q := qaRequest()
	q.Limit = 6
	items := []string{
		qaRow,
		strings.Replace(qaRow, "000001", "600000", 1),
		strings.Replace(qaRow, "2026-07-22", "2026-07-25", 1),
		strings.Replace(qaRow, "2026-07-24", "2026-07-23", 1),
		strings.Replace(qaRow, `"002288573137116577792"`, "2288573137116577792", 1),
		strings.Replace(qaRow, "false", "null", 1),
	}
	r, err := meoz.ReadQA(t.Context(), q, historyFile(0, 6, historyBody(qaCols, 0, 6, 6, items...)))
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrInvalidTime) || len(r.Records) != 1 || len(r.Failures) != 5 {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if v.QAID != "002288573137116577792" || v.ID != q.ID || v.Asked.String() != "2026-07-22T11:30:00+08:00" || v.Answered.String() != "2026-07-24T09:10:00+08:00" || v.Revision != 1 || v.Ambiguous {
		t.Fatal("原始标识或时间有差异")
	}
	if _, err := v.Answer(); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
}

func TestQATextAndVersionBoundary(t *testing.T) {
	q := qaRequest()
	first := historyFile(0, 1, historyBody(qaTexts, 0, 1, 2, qaFull))
	if _, err := meoz.ReadQA(t.Context(), q, first); !errors.Is(err, model.ErrProtocol) {
		t.Fatal(err)
	}
	q.IncludeText = true
	a := historyFile(0, 1, historyBody(qaTexts, 0, 1, 2, qaFull))
	second := strings.NewReplacer("合成回答", "<html>blocked</html>", "1,false", "2,true").Replace(qaFull)
	b := historyFile(1, 1, historyBody(qaTexts, 1, 1, 2, second))
	r, err := meoz.ReadQA(t.Context(), q, a, b)
	if !errors.Is(err, meoz.ErrAmbiguousAnswer) || !errors.Is(err, content.ErrHTML) || len(r.Records) != 2 || len(r.Failures) != 2 {
		t.Fatal(err, r)
	}
	v, w := r.Records[0].Value, r.Records[1].Value
	if s, e := w.Question(); e != nil || s != "合成问题" || !w.Ambiguous || w.Revision != 2 {
		t.Fatal(e)
	}
	if _, e := w.Answer(); !errors.Is(e, content.ErrHTML) {
		t.Fatal(e)
	}
	if s, e := v.Answer(); e != nil || s != "合成回答" {
		t.Fatal(e)
	}
	raw, e := json.Marshal(v)
	if e != nil || strings.Contains(string(raw)+fmt.Sprintf("%#v %+v", v, v), "合成") {
		t.Fatal("正文不应写入元数据或调试输出")
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if _, e := v.Answer(); !errors.Is(e, model.ErrNotCovered) {
		t.Fatal("元数据回读后应清除旧正文")
	}
}

func TestQATransport(t *testing.T) {
	for _, include := range []bool{false, true} {
		calls := 0
		q := qaRequest()
		fields, item := qaCols, qaRow
		if include {
			fields, item = qaTexts, qaFull
			q.ID.Venue, q.ID.Code = model.VenueXSHG, "600000"
			item = strings.Replace(item, "000001", "600000", 1)
		}
		tr := historyTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			var req struct {
				API    string `json:"apiname"`
				Key    string `json:"apikey"`
				Fields string
				Params struct {
					Symbols, Date, Version string
					Limit, Offset          int
				}
			}
			want := "000001.SZ"
			if include {
				want = "600000.SH"
			}
			if calls != 1 || r.URL.String() != "https://hist.meoz.cn:6688/api" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Key != "test-secret" || req.API != "interactive_qa" || req.Fields != strings.ReplaceAll(fields, `"`, "") || req.Params.Symbols != want || req.Params.Date != "20260724" || req.Params.Version != "all" || req.Params.Limit != 1 || req.Params.Offset != 0 {
				t.Fatal("查询产品、日期、字段或标的不符")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(historyBody(fields, 0, 1, 1, item)))}, nil
		})
		c, err := meoz.NewHistoryClient(meoz.HistoryConfig{Transport: tr, Products: []meoz.Product{meoz.InteractiveQA, meoz.CompanyAnnouncements}, Token: gc.NewTokenSource(gc.AccessToken{Value: "test-secret"}, nil), AllowQAText: include, Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Hour}}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		bad := q
		bad.Day = "2026-06-25"
		if _, err = gc.Query(t.Context(), c, meoz.QAEndpoint(), historySelection, bad); !errors.Is(err, model.ErrNotCovered) {
			t.Fatal(err)
		}
		bad = q
		bad.ID.Venue, bad.ID.Code = model.VenueBJSE, "920001"
		if _, err = gc.Query(t.Context(), c, meoz.QAEndpoint(), historySelection, bad); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal(err)
		}
		if !include {
			bad = q
			bad.IncludeText = true
			if _, err = gc.Query(t.Context(), c, meoz.QAEndpoint(), historySelection, bad); !errors.Is(err, model.ErrUnauthorized) {
				t.Fatal(err)
			}
		}
		q.IncludeText = include
		r, err := gc.Query(t.Context(), c, meoz.QAEndpoint(), historySelection, q)
		if err != nil || len(r.Records) != 1 || r.Records[0].Value.ID != q.ID || calls != 1 {
			t.Fatal(err, r)
		}
		if _, err = gc.Query(t.Context(), c, meoz.AnnouncementEndpoint(), historySelection, announceQuery); !errors.Is(err, model.ErrRateLimited) || calls != 1 {
			t.Fatal(err, calls)
		}
	}
}

func TestQASameIDAndVersion(t *testing.T) {
	q := qaRequest()
	q.Limit = 2
	q.IncludeText = true
	other := strings.Replace(qaFull, "合成回答", "另一回答", 1)
	r, err := meoz.ReadQA(t.Context(), q, historyFile(0, 2, historyBody(qaTexts, 0, 2, 2, qaFull, other)))
	if !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 {
		t.Fatal("同一原始修订编号不应选取一行或声明完整", err)
	}
}
