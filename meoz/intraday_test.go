package meoz_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type stockReply struct {
	center  meoz.IntradayCenter
	product meoz.Product
	params  string
	fields  string
	status  int
	body    string
}

func (p stockReply) client(t *testing.T) *gc.Client {
	t.Helper()
	calls := 0
	t.Cleanup(func() {
		if calls != 1 {
			t.Errorf("实发 %d 次", calls)
		}
	})
	tr := historyTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var sent struct {
			Key     string       `json:"apikey"`
			Product meoz.Product `json:"apiname"`
			Fields  string
			Params  map[string]any
		}
		var params map[string]any
		if r.Method != "POST" || r.URL.String() != "https://"+string(p.center)+".meoz.cn:6688/api" || json.NewDecoder(r.Body).Decode(&sent) != nil || sent.Key != "test-key" || sent.Product != p.product || sent.Fields != p.fields || json.Unmarshal([]byte(p.params), &params) != nil || !reflect.DeepEqual(sent.Params, params) {
			t.Fatal("产品、地址、凭据或范围不符")
		}
		return &http.Response{StatusCode: p.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(p.body))}, nil
	})
	c, err := meoz.NewIntradayClient(meoz.IntradayConfig{Center: p.center, Products: []meoz.Product{p.product}, Token: gc.NewTokenSource(gc.AccessToken{Value: "test-key"}, nil), Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func nameQuery() meoz.NameChangeQuery {
	return meoz.NameChangeQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000011"}, Announcements: model.DateRange{Start: "2023-12-12", End: "2023-12-31"}}
}

func TestNameChangeByAnnouncement(t *testing.T) {
	q := nameQuery()
	q.Limit = 3
	const fields = "code,symbol,name,start_date,end_date,ann_date,change_reason"
	p := stockReply{meoz.Shanghai, meoz.NameChanges, `{"symbols":"000011","ann_startdate":"20231212","ann_enddate":"20231231","limit":3}`, fields, 200,
		response(complete, strings.ReplaceAll(complete, "000011", "000012"), strings.Replace(complete, "20231212", "20240101", 1))}
	c := p.client(t)
	if gc.Check(c, meoz.ListingEndpoint(), historySelection, meoz.ListingQuery{ID: q.ID, Status: "L"}) == nil || gc.Check(c, meoz.AnnouncementEndpoint(), historySelection, announceQuery) == nil {
		t.Fatal("不应授予其他产品")
	}
	out, err := gc.Query(t.Context(), c, meoz.NameChangeEndpoint(), historySelection, q)
	for _, cause := range []error{model.ErrInvalidTime, model.ErrInvalidInstrumentID, meoz.ErrPageBoundary, gc.ErrTruncated, meoz.ErrStockHistory} {
		if !errors.Is(err, cause) {
			t.Errorf("缺少 %v: %v", cause, err)
		}
	}
	if out.Completeness != model.Partial || len(out.Records) != 1 || out.Records[0].Value.Start != "2024-01-01" || out.Meta.Collected == nil || out.Meta.Method != model.MethodOnline || *out.Meta.Coverage.Dates != q.Announcements {
		t.Fatal(out, err)
	}
}

func TestIntradayDenials(t *testing.T) {
	q := nameQuery()
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{403, "", model.ErrUnauthorized}, {200, `{"code":403,"message":"private"}`, model.ErrUnauthorized},
		{429, "", model.ErrRateLimited}, {200, `{"code":429}`, model.ErrRateLimited}, {200, `{"code":1002}`, meoz.ErrNotReady},
		{200, response(), model.ErrNotCovered}, {200, response(complete), meoz.ErrStockHistory},
	} {
		p := stockReply{meoz.Shenzhen, meoz.NameChanges, `{"symbols":"000011","ann_startdate":"20231212","ann_enddate":"20231231","limit":500}`, "code,symbol,name,start_date,end_date,ann_date,change_reason", tc.status, tc.body}
		r, err := gc.Query(t.Context(), p.client(t), meoz.NameChangeEndpoint(), historySelection, q)
		if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "test-key") {
			t.Fatal(r, err)
		}
	}
}

func TestIntradayBeforeTransport(t *testing.T) {
	tr := historyTransport(func(*http.Request) (*http.Response, error) { t.Fatal("未获准请求出站"); return nil, nil })
	cfg := meoz.IntradayConfig{Center: meoz.Shenzhen, Transport: tr, Products: []meoz.Product{meoz.StockBasics, meoz.NameChanges}}
	q := nameQuery()
	for _, key := range []gc.TokenSource{{}, gc.NewTokenSource(gc.AccessToken{Value: "old", ExpiresAt: time.Unix(1, 0)}, nil)} {
		cfg.Token = key
		c, err := meoz.NewIntradayClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := gc.Query(t.Context(), c, meoz.NameChangeEndpoint(), historySelection, q); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatal(err)
		}
		if gc.Check(c, meoz.ListingEndpoint(), historySelection, meoz.ListingQuery{ID: q.ID}) == nil {
			t.Fatal("不默认按 L 查询")
		}
		bad := q
		bad.ID.Venue = "XSHG"
		if gc.Check(c, meoz.NameChangeEndpoint(), historySelection, bad) == nil {
			t.Fatal("跨场所裸码")
		}
	}
	cfg.Center = "hist"
	if _, err := meoz.NewIntradayClient(cfg); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	cfg.Center = meoz.Shanghai
	cfg.Products = []meoz.Product{meoz.CompanyAnnouncements}
	if _, err := meoz.NewIntradayClient(cfg); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestReportedListing(t *testing.T) {
	const fields = "code,symbol,name,fullname,exchange,curr_type,list_status,list_date,delist_date"
	const item = `["832317.BJ","832317","甲",null,"BSE","CNY","D","20211115","20250410"]`
	q := meoz.ListingQuery{ID: model.InstrumentID{Market: "CN", Venue: "BJSE", Asset: "stock", Code: "832317"}, Status: "D"}
	for _, tc := range []struct {
		row  string
		want error
		n    int
	}{
		{item, nil, 1},
		{strings.Replace(item, `"20250410"`, "null", 1), model.ErrNotCovered, 1},
		{strings.Replace(item, "20250410", "20201115", 1), model.ErrInvalidTime, 0},
		{strings.Replace(item, ".BJ", ".SZ", 1), model.ErrInvalidInstrumentID, 0},
		{strings.Replace(item, "BSE", "SSE", 1), model.ErrProtocol, 0},
		{strings.Replace(item, `"D"`, `"P"`, 1), model.ErrProtocol, 0},
		{item + "," + item, gc.ErrKeyConflict, 0},
	} {
		body := `{"code":200,"data":{"fields":["` + strings.ReplaceAll(fields, ",", `","`) + `"],"items":[` + tc.row + `]}}`
		p := stockReply{meoz.Shenzhen, meoz.StockBasics, `{"symbols":"832317","exchange":"BSE","list_status":"D"}`, fields, 200, body}
		r, err := gc.Query(t.Context(), p.client(t), meoz.ListingEndpoint(), historySelection, q)
		if !errors.Is(err, tc.want) || len(r.Records) != tc.n || tc.n > 0 && r.Records[0].Value.Listed != "2021-11-15" {
			t.Fatal(r, err)
		}
	}
}
