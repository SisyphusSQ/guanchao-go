package ashareapi_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	noticeHead  = `{"ok":true,"endpoint":"notice","tier":"standard","source":"multi",`
	noticeItem  = `{"symbol":"sh600000","time":"2026-07-24 21:00:00","update_time":"2026-07-24 21:10:00","type":"0","newstype":"01010503,010113","id":"nos1001","title":"同标题","url":"https://example.invalid/?key=private"}`
	noticeQuery = "notice?code=sh600000&limit=1&offset="
)

func noticeReply(total, rows string) string {
	return noticeHead + `"data":{` + total + `"data":[` + rows + `]}}`
}

func TestNoticeHistory(t *testing.T) {
	second := strings.Replace(noticeItem, "nos1001", "nos1002", 1)
	c := fixtureAccount(t, ashareapi.StockNotices, accountReply{noticeQuery + "0&type=0", 200, noticeReply(`"total":2,`, noticeItem)}, accountReply{noticeQuery + "1&type=0", 200, noticeReply(`"total":2,`, second)})
	q := ashareapi.StockNoticeQuery{Stock: newsSH, Type: "01010503", Limit: 1, MaxPages: 2}
	if _, err := guanchao.Query(t.Context(), c, ashareapi.StockNoticeEndpoint(), newsSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	q.Type = "0"
	r, err := guanchao.Query(t.Context(), c, ashareapi.StockNoticeEndpoint(), newsSelection, q)
	if err != nil || len(r.Records) != 2 || r.Meta.Precision != model.PrecisionUnknown {
		t.Fatal(r, err)
	}
	a, b := r.Records[0], r.Records[1]
	if a.Value.ID != "nos1001" || b.Value.ID != "nos1002" || !a.Value.HasLink || !a.Value.Received.Time().Before(b.Value.Received.Time()) ||
		a.Value.NewsType != "01010503,010113" || b.Value.Offset != 1 || *b.Value.Total != 2 || *a.Meta.Collected != a.Value.Received || a.Value.RawUpdateTime != "2026-07-24 21:10:00" {
		t.Fatal(a, b)
	}
	wire, err := json.Marshal(r)
	if err != nil || strings.Contains(string(wire), "private") {
		t.Fatal("序列化或链接隔离失败")
	}
}

func TestNoticeStops(t *testing.T) {
	first := accountReply{noticeQuery + "0", 200, noticeReply(`"total":3,`, noticeItem)}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
		count  int
	}{
		{"refused", 403, "", model.ErrUnauthorized, 1},
		{"changed", 200, noticeReply(`"total":4,`, noticeItem), guanchao.ErrSnapshotChanged, 1},
		{"repeated", 200, noticeReply(`"total":3,`, noticeItem), guanchao.ErrRepeatedPage, 1},
		{"conflict", 200, noticeReply(`"total":3,`, strings.Replace(noticeItem, "同标题", "变化", 1)), guanchao.ErrKeyConflict, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureAccount(t, ashareapi.StockNotices, first, accountReply{noticeQuery + "1", tc.status, tc.body})
			q := ashareapi.StockNoticeQuery{Stock: newsSH, Limit: 1, MaxPages: 3}
			r, err := guanchao.Query(t.Context(), c, ashareapi.StockNoticeEndpoint(), newsSelection, q)
			if !errors.Is(err, tc.want) || !errors.Is(err, guanchao.ErrTruncated) || len(r.Records) != tc.count || r.Empty() {
				t.Fatal(r, err)
			}
		})
	}
}

func TestNoticeBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
		count      int
	}{
		{"budget", noticeReply(`"total":3,`, noticeItem), guanchao.ErrPageLimit, 1},
		{"unknown", noticeReply("", noticeItem), guanchao.ErrTruncated, 1},
		{"empty", noticeReply(`"total":0,`, ""), model.ErrNotCovered, 0},
		{"wrong", noticeReply(`"total":1,`, strings.Replace(noticeItem, "sh600000", "sz000001", 1)), model.ErrProtocol, 0},
		{"rate", strings.Replace(noticeReply(`"total":1,`, noticeItem), noticeHead, noticeHead+`"reason":"rate_limited",`, 1), model.ErrRateLimited, 1},
		{"filtered", noticeReply(`"total":1,`, noticeItem), model.ErrNotCovered, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureAccount(t, ashareapi.StockNotices, accountReply{noticeQuery + "0", 200, tc.body})
			q := ashareapi.StockNoticeQuery{Stock: newsSH, Limit: 1, MaxPages: 1}
			if tc.name == "filtered" {
				q.Dates = &model.DateRange{Start: "2026-07-23", End: "2026-07-23"}
			}
			r, err := guanchao.Query(t.Context(), c, ashareapi.StockNoticeEndpoint(), newsSelection, q)
			if !errors.Is(err, tc.want) || len(r.Records) != tc.count || r.Empty() {
				t.Fatal(r, err)
			}
		})
	}
}

func TestNoticeHistoryPosition(t *testing.T) {
	c := fixtureAccount(t, ashareapi.StockNotices, accountReply{noticeQuery + "900", 200, noticeReply(`"total":901,`, noticeItem)})
	q := ashareapi.StockNoticeQuery{Stock: newsSH, Offset: 900, Limit: 1, MaxPages: 1}
	r, err := guanchao.Query(t.Context(), c, ashareapi.StockNoticeEndpoint(), newsSelection, q)
	if !errors.Is(err, guanchao.ErrTruncated) || len(r.Records) != 1 || r.Records[0].Value.Offset != 900 || r.Failures[0].Object != "prefix" {
		t.Fatal(r, err)
	}
}

func TestNoticeBatchRestrictions(t *testing.T) {
	queries := []ashareapi.StockNoticeQuery{{Stock: newsSH, Limit: 1, MaxPages: 1}, {Stock: newsSZ, Limit: 1, MaxPages: 1}}
	plan := guanchao.Pagination[ashareapi.StockNoticeQuery, ashareapi.NoticeItem]{Key: func(item ashareapi.NoticeItem) string { return item.ID }}
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"missing-data", noticeHead + `"reason":"rate_limited"}`, model.ErrProtocol},
		{"missing-ok", `{"reason":"upstream_rate_limited"}`, model.ErrProtocol},
		{"wait", noticeHead + `"retry_after_s":30}`, model.ErrProtocol},
		{"trial", `{"ok":true,"endpoint":"notice","tier":"trial","reason":"rate_limited"}`, model.ErrUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureAccount(t, ashareapi.StockNotices, accountReply{noticeQuery + "0", 200, tc.body})
			items, err := guanchao.QueryBatch(t.Context(), c, ashareapi.StockNoticeEndpoint(), newsSelection, queries, plan)
			if !errors.Is(items[0].Err, tc.want) || !errors.Is(items[0].Err, model.ErrRateLimited) || !errors.Is(items[1].Err, guanchao.ErrBatchStopped) || !errors.Is(err, model.ErrRateLimited) {
				t.Fatal(items, err)
			}
		})
	}
}
