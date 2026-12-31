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

const (
	headTime    = "2026-12-24 10:00:01"
	flashFirst  = "flash?index=0&limit=2"
	flashSecond = "flash?index=2&limit=2"
)

func flashRow(id, when string) string {
	return fmt.Sprintf(`{"id":%q,"time":%q,"source":"合成","title":"标题","content":"受限文字","url":"https://example.org/item?private=1"}`, id, when)
}
func flashBody(index int, extra string, items ...string) string {
	return fmt.Sprintf(`{"ok":true,"endpoint":"flash","source":"multi","tier":"standard","meta":{"index":%d,"returned":%d%s},"data":[%s]}`, index, len(items), extra, strings.Join(items, ","))
}
func readFlash(t *testing.T, q as.FlashQuery, replies ...accountReply) (model.Result[as.FlashItem], error) {
	t.Helper()
	c := fixtureAccount(t, as.MarketFlash, replies...)
	return g.Query(t.Context(), c, as.FlashEndpoint(), newsSelection, q)
}

func TestFlashWindowAndResume(t *testing.T) {
	a, b, c := flashRow("A", headTime), flashRow("B", headTime), flashRow("C", headTime)
	old := flashRow("old", "2026-12-23 15:00:00")
	q := as.FlashQuery{Limit: 2, MaxPages: 3}
	r, err := readFlash(t, q,
		accountReply{flashFirst, 200, flashBody(0, `,"next_index":2`, b, a)},
		accountReply{flashSecond, 200, flashBody(2, `,"next_index":4`, c, old)})
	keys, e := as.FlashBoundary(r)
	if err != nil || e != nil || len(keys) != 3 || keys[0].ID != "B" || keys[1].ID != "A" || keys[2].ID != "C" || !r.Records[2].Value.HasLink || !r.Records[2].Value.HasContent || r.Meta.Precision != model.PrecisionUnknown || r.Records[2].Meta.Collected == nil {
		t.Fatal(r, err, e)
	}
	raw, e := json.Marshal(r)
	if e != nil || strings.Contains(string(raw), "受限文字") || strings.Contains(string(raw), "private") {
		t.Fatal("泄露正文或链接", e)
	}
	saved, e := json.Marshal(keys)
	if e != nil || json.Unmarshal(saved, &q.Previous) != nil {
		t.Fatal("保存同秒键", e)
	}
	newItem := `{"id":"new","time":"2026-12-25 09:00:00","title":"","url":""}`
	added := flashRow("D", headTime)
	r, err = readFlash(t, q,
		accountReply{flashFirst, 200, flashBody(0, `,"next_index":2`, newItem, b)},
		accountReply{flashSecond, 200, flashBody(2, `,"next_index":4`, added, c)},
		accountReply{"flash?index=4&limit=2", 200, flashBody(4, `,"next_index":6`, a, old)})
	if err != nil || len(r.Records) != 5 {
		t.Fatal(r, err)
	}
	for i, id := range []string{"new", "B", "D", "C", "A"} {
		v := r.Records[i].Value
		if v.ID != id || v.Overlap != (i != 0 && i != 2) || v.Index != i/2*2 || v.Row != i%2+1 {
			t.Fatal(i, v)
		}
	}
	if v := r.Records[0].Value; v.HasContent || v.HasLink || v.Publisher != "" {
		t.Fatal("臆测缺省字段")
	}
	next, e := as.FlashBoundary(r)
	if e != nil || len(next) != 1 || next[0].ID != "new" {
		t.Fatal(next, e)
	}
}

func TestFlashStopsWithoutAdvancing(t *testing.T) {
	a, b := flashRow("A", headTime), flashRow("B", headTime)
	first := accountReply{flashFirst, 200, flashBody(0, `,"next_index":2`, a, b)}
	q := as.FlashQuery{Limit: 2, MaxPages: 2}
	for _, tc := range []struct {
		name  string
		reply accountReply
		want  error
	}{
		{"permission", accountReply{flashSecond, 403, ""}, model.ErrUnauthorized},
		{"throttled", accountReply{flashSecond, 429, ""}, model.ErrRateLimited},
		{"source", accountReply{flashSecond, 200, strings.Replace(flashBody(2, "", a), "multi", "other", 1)}, g.ErrSnapshotChanged},
		{"changed", accountReply{flashSecond, 200, flashBody(2, "", strings.Replace(a, "标题", "更改", 1))}, g.ErrKeyConflict},
		{"retimed", accountReply{flashSecond, 200, flashBody(2, "", flashRow("A", "2026-12-23 08:00:00"))}, g.ErrKeyConflict},
		{"repeat", accountReply{flashSecond, 200, flashBody(2, "", b)}, g.ErrRepeatedPage},
		{"empty", accountReply{flashSecond, 200, flashBody(2, "")}, model.ErrNotCovered},
		{"newer", accountReply{flashSecond, 200, flashBody(2, "", flashRow("C", "2026-12-24 10:00:02"))}, g.ErrSnapshotChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := readFlash(t, q, first, tc.reply)
			wantRows := 2
			if tc.want == g.ErrKeyConflict {
				wantRows = 1
			}
			if !errors.Is(err, tc.want) || !errors.Is(err, g.ErrTruncated) || !errors.Is(err, model.ErrPartial) || len(r.Records) != wantRows || wantRows == 1 && r.Records[0].Value.ID != "B" {
				t.Fatal(r, err)
			}
			if keys, e := as.FlashBoundary(r); e == nil || len(keys) != 0 {
				t.Fatal("缺页不可前移")
			}
		})
	}
	q.MaxPages = 1
	r, err := readFlash(t, q, first)
	if !errors.Is(err, g.ErrPageLimit) || !errors.Is(err, g.ErrTruncated) || len(r.Records) != 2 {
		t.Fatal(err)
	}
	q.Previous = []as.FlashKey{{Publisher: "合成", Upstream: "multi", RawTime: headTime, ID: "missing"}}
	r, err = readFlash(t, q, accountReply{flashFirst, 200, flashBody(0, "", a, flashRow("old", "2026-12-24 09:00:01"))})
	if !errors.Is(err, g.ErrSnapshotChanged) || len(r.Records) != 1 {
		t.Fatal("边界缺失", err)
	}
}

func TestFlashMetadataAndRights(t *testing.T) {
	a := flashRow("A", headTime)
	first := flashBody(0, `,"next_index":2`, a, flashRow("B", headTime))
	q := as.FlashQuery{Limit: 2, MaxPages: 3}
	for _, tc := range []struct {
		name, body string
		want       error
		rows       int
	}{
		{"wrong_endpoint", strings.Replace(first, `"flash"`, `"news"`, 1), model.ErrProtocol, 0},
		{"trial", strings.Replace(first, "standard", "trial", 1), model.ErrUnauthorized, 0},
		{"wrong_index", strings.Replace(first, `"index":0`, `"index":20`, 1), model.ErrProtocol, 0},
		{"wrong_count", strings.Replace(first, `"returned":2`, `"returned":3`, 1), model.ErrProtocol, 0},
		{"wrong_next", strings.Replace(first, `"next_index":2`, `"next_index":1`, 1), model.ErrProtocol, 0},
		{"missing_identity", flashBody(0, "", flashRow("", headTime), a), model.ErrProtocol, 1},
		{"empty", flashBody(0, ""), model.ErrNotCovered, 0},
		{"missing_time", flashBody(0, "", flashRow("X", "")), model.ErrProtocol, 0},
		{"full_unconfirmed", flashBody(0, "", a, flashRow("B", headTime)), g.ErrTruncated, 2},
		{"wait", strings.Replace(first, `"ok":true`, `"ok":true,"retry_after_s":1`, 1), model.ErrRateLimited, 2},
		{"stale", strings.Replace(first, `"ok":true`, `"ok":true,"stale":true`, 1), model.ErrNotCovered, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, e := readFlash(t, q, accountReply{flashFirst, 200, tc.body})
			if !errors.Is(e, tc.want) || len(r.Records) != tc.rows {
				t.Fatal(e, len(r.Records))
			}
		})
	}
	key := as.FlashKey{Publisher: "合成", Upstream: "multi", RawTime: headTime, ID: "A"}
	for _, bad := range []as.FlashQuery{{Limit: 201, MaxPages: 1}, {Limit: 10}, {Limit: 1, MaxPages: 2, Previous: []as.FlashKey{key, key}}} {
		if _, e := readFlash(t, bad); !errors.Is(e, model.ErrInvalidRequest) {
			t.Fatal("非法请求不能出站", e)
		}
	}
	if e := g.Check(fixtureAccount(t, as.StockNews), as.FlashEndpoint(), newsSelection, q); e == nil {
		t.Fatal("个股新闻权限不能用于市场快讯")
	}
}
