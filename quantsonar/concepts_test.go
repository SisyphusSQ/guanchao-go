package quantsonar_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

const (
	boardA = `{"trade_date":"20240621","symbol":"A.DC","name":"示例","idx_type":"概念","level":1,"future":true}`
	boardB = `{"trade_date":"20240621","symbol":"B.DC","name":"示例","idx_type":"概念","level":"甲"}`
	shA    = `{"trade_date":"20240621","symbol":"A.DC","con_symbol":"600000.SH","name":"甲"}`
	shB    = `{"trade_date":"20240621","symbol":"B.DC","con_symbol":"600000.SH","name":"甲"}`
	szA    = `{"trade_date":"20240621","symbol":"A.DC","con_symbol":"000001.SZ","name":null}`
)

func conceptClient(t *testing.T, product qs.Product, filter url.Values, status int, rows ...string) (*gc.Client, *int) {
	t.Helper()
	path := "/v1/market/concepts"
	if product == qs.ConceptMembers {
		path = "/v1/market/concept-members"
	}
	filter.Set("trade_date", "20240621")
	sent := 0
	c, err := qs.NewClient(qs.Config{
		Token:    gc.NewTokenSource(gc.AccessToken{Value: secret}, nil),
		Products: []qs.Product{product},
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			sent++
			if r.Method != "GET" || r.URL.Path != path || r.URL.Query().Encode() != filter.Encode() || r.Header.Get("X-API-Key") != secret {
				t.Fatal("路由、过滤或认证错误")
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("[" + strings.Join(rows, ",") + "]"))}, nil
		}),
	}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &sent
}
func TestConceptLabels(t *testing.T) {
	q := qs.ConceptQuery{Day: requested.ExDate, Name: "示例", Type: "概念"}
	c, n := conceptClient(t, qs.Concepts, url.Values{"name": {q.Name}, "idx_type": {q.Type}}, 200, boardA, boardB)
	r, err := gc.Query(t.Context(), c, qs.ConceptEndpoint(), selection, q)
	if !errors.Is(err, qs.ErrUnverifiedConcepts) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || *n != 1 || r.Meta.Collected == nil || r.Meta.Coverage.Dates.Start != q.Day {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Name != b.Name || a.Code == b.Code || a.Zone != "Asia/Shanghai" || a.Level != "1" || b.Level != "甲" || a.Type != q.Type {
		t.Fatal(a, b)
	}
	q = qs.ConceptQuery{Day: q.Day, Code: a.Code}
	c, _ = conceptClient(t, qs.Concepts, url.Values{"symbol": {q.Code}}, 200, boardA)
	exact, err := gc.Query(t.Context(), c, qs.ConceptEndpoint(), selection, q)
	if err != nil || len(exact.Records) != 1 || exact.Records[0].Value != a {
		t.Fatal(exact, err)
	}
	c, _ = conceptClient(t, qs.Concepts, url.Values{"symbol": {q.Code}}, 200, boardB)
	if _, err := gc.Query(t.Context(), c, qs.ConceptEndpoint(), selection, q); !errors.Is(err, model.ErrProtocol) {
		t.Fatal(err)
	}
}
func TestConceptMemberDirections(t *testing.T) {
	q := qs.ConceptMemberQuery{Day: requested.ExDate, ID: requested.ID}
	c, n := conceptClient(t, qs.ConceptMembers, url.Values{"con_symbol": {"600000.SH"}}, 200, shA, shB)
	for _, bad := range []qs.ConceptMemberQuery{{Day: q.Day}, {Code: "A.DC"}, {Day: q.Day, Code: " "}, {Day: q.Day, ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetIndex, Code: "000001"}}} {
		if _, err := gc.Query(t.Context(), c, qs.ConceptMemberEndpoint(), selection, bad); err == nil || *n != 0 {
			t.Fatal(err, *n)
		}
	}
	r, err := gc.Query(t.Context(), c, qs.ConceptMemberEndpoint(), selection, q)
	if !errors.Is(err, qs.ErrUnverifiedConcepts) || len(r.Records) != 2 || r.Records[0].Value.Code == r.Records[1].Value.Code {
		t.Fatal(r, err)
	}
	board := qs.ConceptMemberQuery{Day: q.Day, Code: "A.DC"}
	c, _ = conceptClient(t, qs.ConceptMembers, url.Values{"symbol": {board.Code}}, 200, szA, shA)
	back, err := gc.Query(t.Context(), c, qs.ConceptMemberEndpoint(), selection, board)
	if !errors.Is(err, model.ErrPartial) || len(back.Records) != 2 || back.Records[1].Value != r.Records[0].Value || back.Records[0].Value.Name != "" || back.Records[0].Value.ID.Venue != "XSHE" {
		t.Fatal(back, err)
	}
	q.Code = board.Code
	c, _ = conceptClient(t, qs.ConceptMembers, url.Values{"symbol": {q.Code}, "con_symbol": {"600000.SH"}}, 200, shA)
	pair, err := gc.Query(t.Context(), c, qs.ConceptMemberEndpoint(), selection, q)
	if err != nil || len(pair.Records) != 1 || pair.Records[0].Value != r.Records[0].Value {
		t.Fatal(pair, err)
	}
	if _, err := json.Marshal(pair); err != nil {
		t.Fatal(err)
	}
}
func TestConceptConflicts(t *testing.T) {
	c, _ := conceptClient(t, qs.ConceptMembers, url.Values{"symbol": {"A.DC"}}, 200, shA, szA, shA, shB)
	q := qs.ConceptMemberQuery{Day: requested.ExDate, Code: "A.DC"}
	r, err := gc.Query(t.Context(), c, qs.ConceptMemberEndpoint(), selection, q)
	if !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Symbol != "000001.SZ" {
		t.Fatal(r, err)
	}
	c, _ = conceptClient(t, qs.Concepts, url.Values{}, 200, boardA, boardA, boardB)
	labels, err := gc.Query(t.Context(), c, qs.ConceptEndpoint(), selection, qs.ConceptQuery{Day: q.Day})
	if !errors.Is(err, gc.ErrKeyConflict) || len(labels.Records) != 1 || labels.Records[0].Value.Code != "B.DC" {
		t.Fatal(labels, err)
	}
}
func TestConceptUnknownAndDenied(t *testing.T) {
	q := qs.ConceptMemberQuery{Day: requested.ExDate, Code: "A.DC", ID: requested.ID}
	for _, tc := range []struct {
		status int
		rows   []string
		want   error
	}{
		{200, nil, model.ErrNotCovered}, {403, nil, gc.ErrPermissionDenied}, {429, nil, model.ErrRateLimited},
		{200, []string{szA}, model.ErrProtocol}, {200, []string{shB}, model.ErrProtocol},
		{200, []string{strings.Replace(shA, "20240621", "20240620", 1)}, model.ErrProtocol},
		{200, []string{strings.Replace(shA, `"symbol"`, `"symbol":"B.DC","symbol"`, 1)}, model.ErrProtocol},
	} {
		c, n := conceptClient(t, qs.ConceptMembers, url.Values{"symbol": {q.Code}, "con_symbol": {"600000.SH"}}, tc.status, tc.rows...)
		r, err := gc.Query(t.Context(), c, qs.ConceptMemberEndpoint(), selection, q)
		if !errors.Is(err, tc.want) || r.Empty() || len(r.Records) != 0 || *n != 1 {
			t.Fatal(tc.want, err, *n)
		}
	}
}
