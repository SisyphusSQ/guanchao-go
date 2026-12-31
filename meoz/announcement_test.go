package meoz_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	announceFields = `"symbol","event_date","title","announcement_type","content_url"`
	firstItem      = `["000001","20260724","相同标题","other","https://example.invalid/?signature=private"]`
	nextItem       = `["600000","2026-07-24 00:00:00","相同标题","unknown",null]`
)

var historySelection = guanchao.Selection{Source: meoz.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
var announceQuery = meoz.HistoryQuery{Day: "2026-07-24", Limit: 1, MaxPages: 3}

func historyBody(fields string, offset, limit, total int, items ...string) string {
	return fmt.Sprintf(`{"code":200,"data":{"fields":[%s],"items":[%s],"total":%d,"limit":%d,"offset":%d},"message":"success"}`, fields, strings.Join(items, ","), total, limit, offset)
}

func historyFile(offset, limit int, body string) meoz.HistoryPage {
	at, _ := model.ParseInstant(fmt.Sprintf("2026-07-25T10:03:%02d+08:00", offset))
	return meoz.HistoryPage{Page: meoz.Page{HTTPStatus: 200, Limit: limit, Offset: offset, Collected: at}, Body: strings.NewReader(body)}
}

func TestRetainedAnnouncements(t *testing.T) {
	ctx := t.Context()
	one := historyFile(0, 1, historyBody(announceFields, 0, 1, 2, firstItem))
	withSummary := strings.Replace(nextItem, "null]", `null,"private"]`, 1)
	two := historyFile(1, 1, historyBody(announceFields+`,"summary"`, 1, 1, 2, withSummary))
	r, err := meoz.ReadAnnouncements(ctx, announceQuery, one, two)
	if err != nil || len(r.Records) != 2 || r.Meta.Method != model.MethodFile || r.Meta.Precision != model.PrecisionDate {
		t.Fatal(r, err)
	}
	a, b := r.Records[0], r.Records[1]
	if a.Value.Symbol != "000001" || !a.Value.HasLink || a.Value.Total != 2 || b.Value.Row != 1 || b.Value.Symbol != "600000" || b.Value.HasLink || b.Value.EventDate != "2026-07-24 00:00:00" || b.Value.Offset != 1 || *a.Meta.Collected != one.Collected || *b.Meta.Collected != two.Collected {
		t.Fatal(a, b)
	}
	raw, err := json.Marshal(r)
	if err != nil || strings.Contains(string(raw), "private") {
		t.Fatal("序列化失败或泄露", err)
	}
	q := announceQuery
	q.Limit = 2
	bad := strings.Replace(nextItem, "2026-07-24", "2026-07-23", 1)
	r, err = meoz.ReadAnnouncements(ctx, q, historyFile(0, 2, historyBody(announceFields, 0, 2, 2, firstItem, bad)))
	if !errors.Is(err, model.ErrData) || len(r.Records) != 1 || len(r.Failures) != 1 || r.Failures[0].Object != "row.2" {
		t.Fatal(r, err)
	}
}

func TestHistoryBoundary(t *testing.T) {
	first := historyBody(announceFields, 0, 1, 2, firstItem)
	for _, tc := range []struct {
		name    string
		body    string
		want    error
		records int
	}{
		{"not-ready", `{"code":1002}`, meoz.ErrNotReady, 1},
		{"changed", historyBody(announceFields, 1, 1, 3, nextItem), guanchao.ErrSnapshotChanged, 1},
		{"offset", historyBody(announceFields, 0, 1, 2, nextItem), model.ErrProtocol, 1},
		{"missing", historyBody(announceFields, 1, 1, 2), guanchao.ErrTruncated, 1},
		{"same", historyBody(announceFields, 1, 1, 2, firstItem), guanchao.ErrRepeatedPage, 2},
		{"limited", `{"code":429}`, model.ErrRateLimited, 1},
		{"nil", `{"code":200,"data":null}`, model.ErrProtocol, 1},
		{"duplicate", `{"code":200,"Code":200}`, model.ErrParse, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := meoz.ReadAnnouncements(t.Context(), announceQuery, historyFile(0, 1, first), historyFile(1, 1, tc.body))
			if !errors.Is(err, tc.want) || !errors.Is(err, guanchao.ErrTruncated) || len(r.Records) != tc.records || len(r.Failures) != 1 || r.Failures[0].Object != "offset.1" {
				t.Fatal(r, err)
			}
		})
	}
	q := announceQuery
	q.MaxPages = 1
	r, err := meoz.ReadAnnouncements(t.Context(), q, historyFile(0, 1, first))
	if !errors.Is(err, guanchao.ErrPageLimit) || !errors.Is(err, guanchao.ErrTruncated) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	r, err = meoz.ReadAnnouncements(t.Context(), q, historyFile(0, 1, historyBody(announceFields, 0, 1, 0)))
	if !r.Empty() || err != nil {
		t.Fatal(r, err)
	}
}

type historyTransport func(*http.Request) (*http.Response, error)

func (f historyTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func historyClient(t *testing.T, product meoz.Product, fields string, replies ...string) *guanchao.Client {
	t.Helper()
	const secret = "synthetic-key"
	i := 0
	t.Cleanup(func() {
		if i != len(replies) {
			t.Errorf("请求次数 %d，预期 %d", i, len(replies))
		}
	})
	tr := historyTransport(func(r *http.Request) (*http.Response, error) {
		if i >= len(replies) || r.Method != "POST" || r.URL.String() != "https://hist.meoz.cn:6688/api" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "" {
			t.Fatal("请求路径、方法或头不符")
		}
		var req struct {
			Key    string `json:"apikey"`
			API    string `json:"apiname"`
			Fields string
			Params struct {
				Date, Version string
				Offset, Limit int
			}
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Key != secret || req.API != string(product) || req.Fields != strings.ReplaceAll(fields, `"`, "") || req.Params.Date != "20260724" || req.Params.Version != "all" || req.Params.Offset != i || req.Params.Limit != 1 {
			t.Fatal("认证、产品或分页参数不符")
		}
		body := replies[i]
		i++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	cfg := meoz.HistoryConfig{Transport: tr, Products: []meoz.Product{product}, Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: secret}, nil)}
	c, err := meoz.NewHistoryClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHistoryStops(t *testing.T) {
	c := historyClient(t, meoz.CompanyAnnouncements, announceFields, historyBody(announceFields, 0, 1, 3, firstItem), `{"code":403,"message":"private"}`)
	if _, err := guanchao.Query(t.Context(), c, meoz.AnnouncementEndpoint(), historySelection, meoz.HistoryQuery{}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(t.Context(), c, meoz.AnnouncementEndpoint(), guanchao.Selection{Source: meoz.Source, Method: model.MethodOnline}, announceQuery); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	r, err := guanchao.Query(t.Context(), c, meoz.AnnouncementEndpoint(), historySelection, announceQuery)
	if !errors.Is(err, model.ErrUnauthorized) || !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Symbol != "000001" {
		t.Fatal(r, err)
	}
	raw, e := json.Marshal(r)
	if e != nil || strings.Contains(string(raw)+err.Error(), "private") {
		t.Fatal("原文透传", e)
	}
}
