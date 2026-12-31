package ashareapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	g "github.com/SisyphusSQ/guanchao-go/v2"
	as "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func noticeList(t *testing.T, stock model.InstrumentID, limit int, rows ...string) as.NoticeList {
	t.Helper()
	code := "sh600000"
	if stock == newsSZ {
		code = "sz000001"
	}
	var replies []accountReply
	for offset := 0; offset < len(rows); offset += limit {
		data := strings.Join(rows[offset:min(offset+limit, len(rows))], ",")
		replies = append(replies, accountReply{
			fmt.Sprintf("notice?code=%s&limit=%d&offset=%d", code, limit, offset), 200,
			noticeReply(fmt.Sprintf(`"total":%d,"offset":%d,`, len(rows), offset), strings.ReplaceAll(data, "sh600000", code)),
		})
	}
	q := as.StockNoticeQuery{Stock: stock, Limit: limit, MaxPages: len(replies)}
	c := fixtureAccount(t, as.StockNotices, replies...)
	r, err := g.Query(t.Context(), c, as.StockNoticeEndpoint(), newsSelection, q)
	if err != nil {
		t.Fatal(err)
	}
	return as.NoticeList{Query: q, Result: r}
}

func TestNoticeChanges(t *testing.T) {
	second := strings.Replace(noticeItem, "nos1001", "nos1002", 1)
	third := strings.Replace(noticeItem, "nos1001", "nos1003", 1)
	prior := noticeList(t, newsSH, 1, noticeItem, second)
	data, err := json.Marshal(prior)
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatal(err)
	}
	var saved as.NoticeList
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	// 后一轮总数及分页变化，旧编号移到末页且只改 update_time。
	changed := strings.Replace(noticeItem, "21:10:00", "22:10:00", 1)
	next := noticeList(t, newsSH, 2, third, second, changed)
	r, err := as.CompareNotices(saved, next)
	if err != nil || len(r.Records) != 2 || r.Meta.Method != model.MethodCompute || r.Meta.Origin != model.OriginDerived {
		t.Fatal(err, r)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Previous != nil || a.Current.ID != "nos1003" || b.Previous == nil || b.Previous.ID != "nos1001" || b.Previous.RawUpdateTime == b.Current.RawUpdateTime || !b.Current.Received.Time().After(b.Previous.Received.Time()) {
		t.Fatal(a, b)
	}

	unchanged := noticeList(t, newsSH, 3, changed, third, second)
	r, err = as.CompareNotices(next, unchanged)
	if err != nil || !r.Empty() {
		t.Fatal("只有位置变动", r, err)
	}
	revised := strings.Replace(changed, "同标题", "新标题", 1)
	missing := noticeList(t, newsSH, 3, revised, third)
	r, err = as.CompareNotices(unchanged, missing)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, g.ErrSnapshotChanged) || !errors.Is(err, model.ErrNotCovered) ||
		len(r.Records) != 1 || r.Records[0].Value.Current.Title != "新标题" || len(r.Failures) != 1 || r.Failures[0].Object != "previous.3" {
		t.Fatal("消失不等于撤回", r, err)
	}
}

func TestNoticeChangeBoundaries(t *testing.T) {
	other := strings.Replace(noticeItem, "nos1001", "nos1002", 1)
	prior := noticeList(t, newsSH, 2, noticeItem, other)
	sz := noticeList(t, newsSZ, 2, noticeItem, other)
	if _, err := as.CompareNotices(prior, sz); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("同号异券", err)
	}
	next := noticeList(t, newsSH, 2, noticeItem, other)
	if _, err := as.CompareNotices(next, prior); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("逆序", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*as.NoticeList)
		want error
	}{
		{"dates", func(w *as.NoticeList) { w.Query.Dates = &model.DateRange{Start: "2026-07-24", End: "2026-07-24"} }, g.ErrTruncated},
		{"type", func(w *as.NoticeList) { w.Query.Type = "0" }, model.ErrInvalidRequest},
		{"offset", func(w *as.NoticeList) { w.Query.Offset = 1 }, g.ErrTruncated},
		{"short", func(w *as.NoticeList) { w.Result.Records = w.Result.Records[1:] }, g.ErrTruncated},
		{"reordered", func(w *as.NoticeList) { w.Result.Records[1].Value.Row = 1 }, g.ErrTruncated},
		{"changed_source", func(w *as.NoticeList) { w.Result.Records[1].Value.Upstream = "other" }, g.ErrSnapshotChanged},
		{"wrong_stock", func(w *as.NoticeList) { w.Result.Records[1].Value.Stock = newsSZ }, model.ErrInvalidResult},
		{"missing_id", func(w *as.NoticeList) { w.Result.Records[1].Value.ID = " " }, model.ErrInvalidResult},
		{"conflict", func(w *as.NoticeList) { w.Result.Records[1].Value.ID = "nos1001" }, g.ErrKeyConflict},
		{"stale", func(w *as.NoticeList) { w.Result.Records[1].Value.ServiceStale = true }, model.ErrNotCovered},
		{"rate", func(w *as.NoticeList) { w.Result.Records[1].Value.Reason = "rate_limited" }, model.ErrRateLimited},
		{"overlap", func(w *as.NoticeList) { *w = prior }, model.ErrTimeUncertain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := next
			w.Result.Records = append([]model.Record[as.NoticeItem](nil), next.Result.Records...)
			tc.edit(&w)
			r, err := as.CompareNotices(prior, w)
			if !errors.Is(err, tc.want) || len(r.Records) != 0 || r.Empty() {
				t.Fatal(err, r)
			}
		})
	}
}
