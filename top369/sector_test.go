package top369_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	ts "github.com/SisyphusSQ/guanchao-go/v2/top369"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const key = "controlled-private"
const day = "2025-06-12"

var sel = gc.Selection{Source: ts.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func source(t *testing.T, p ts.Product, q ts.FlowQuery, status int, body string) *gc.Client {
	t.Helper()
	calls := 0
	tr := transport(func(r *http.Request) (*http.Response, error) {
		calls++
		a := r.URL.Query()
		if calls > 1 || r.URL.Host != "api.369.top" || r.URL.Scheme != "https" || r.URL.Path != string(p) || r.Header.Get("X-API-Key") != key || strings.Contains(r.URL.String(), key) || r.Method != "GET" || a.Get("source") != string(q.System) {
			t.Fatal("产品或凭据范围不符")
		}
		if q.Code != "" {
			if a.Get("code") != q.Code || a.Get("start_date") != day || a.Get("end_date") != day || a.Has("date") {
				t.Fatal("单板块范围错误")
			}
		} else if a.Get("date") != day || a.Has("code") || a.Has("start_date") || a.Has("end_date") {
			t.Fatal("截面范围错误")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	cfg := ts.Config{Products: []ts.Product{p}, Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Transport: tr, Windows: []gc.HTTPWindow{{Requests: 2, Period: time.Minute}}}
	c, err := ts.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestIndustryAndIdentity(t *testing.T) {
	q := ts.FlowQuery{Day: day, System: ts.EMIndustry, Code: "BK0123"}
	body := `{"code":200,"data":{"source":"em","code":"BK0123","name":"合成行业","total":1,"rows":[{"date":"2025-06-12","level":1,"close":306.2,"pct_chg":-0.65,"main_net":-9007199254740993,"main_net_pct":0,"super_large_net":null,"medium_net":40}]}}`
	c := source(t, ts.IndustryFlows, q, 200, body)
	if err := gc.Check(c, ts.ConceptFlowEndpoint(), sel, ts.FlowQuery{Day: day, System: ts.EMConcept, Code: "BK0123"}); err == nil {
		t.Fatal("不应同时授权概念")
	}
	r, err := gc.Query(t.Context(), c, ts.IndustryFlowEndpoint(), sel, q)
	if !errors.Is(err, ts.ErrFlowCoverage) || len(r.Records) != 1 || r.Meta.Collected == nil || r.Meta.Coverage.Dates.Start != day {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	cutoff := r.Meta.Collected.Time()
	if _, err := v.MemberQuery("edition", cutoff.Add(-time.Second)); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("取得前使用", err)
	}
	members, err := v.MemberQuery("edition", cutoff)
	if err != nil || members.Key.Version != "edition" || members.Key.System != "em" || members.Code != q.Code || members.Day != q.Day || members.Key.Kind != sector.Industry {
		t.Fatal(members, err)
	}
	if v.Key.Kind != sector.Industry || v.Key.Version != "" || v.Name != "合成行业" || v.Main.Net.Number.String() != "-9007199254740993" || v.Main.Net.Currency != "CNY" || v.Close.Unit != model.UnitIndexPoint || v.Main.Percent.Unit != model.UnitPercent || v.Main.Percent.Number.Sign() != 0 || v.SuperLarge.Net.Missing != model.MissingEmpty || v.Large.Net != nil || v.NetInflow != nil || v.Difference != nil {
		t.Fatal(v)
	}
}

func TestConcept(t *testing.T) {
	q := ts.FlowQuery{Day: day, System: ts.THSConcept}
	body := `{"code":200,"data":{"source":"ths_gn","date":"2025-06-12","total":4,"rows":[
 {"code":"885001.TI","date":"2025-06-12","level":1,"close":6500,"pct_chg":-2.50,"inflow":4.50,"outflow":10,"net_inflow":-5.49,"company_num":2},
 {"code":"885002","date":"2025-06-13","net_inflow":0},
 {"code":"885001","date":"2025-06-12","inflow":1,"outflow":1,"net_inflow":0,"main_net":null}
 ]}}`
	c := source(t, ts.ConceptFlows, q, 200, body)
	r, err := gc.Query(t.Context(), c, ts.ConceptFlowEndpoint(), sel, q)
	if len(r.Records) != 2 || !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, ts.ErrNetDifference) || !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrProtocol) {
		t.Fatal(err, r)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.RawCode != "885001.TI" || a.Code != "885001" || !a.CrossSection || a.Difference.String() != "0.01" || a.NetInflow.Number.String() != "-5.49" || *a.CompanyCount != 2 || a.Main.Net != nil || b.Row != 3 || b.Difference.Sign() != 0 {
		t.Fatal(a, b)
	}
}

func TestStop(t *testing.T) {
	q := ts.FlowQuery{Day: day, System: ts.EMConcept, Code: "BK0123"}
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{401, "", model.ErrUnauthorized}, {403, "", model.ErrUnauthorized}, {429, `{"reason":"rate_limited"}`, model.ErrRateLimited},
		{429, `{"reason":"quota_exhausted"}`, model.ErrQuota}, {404, "", model.ErrNotCovered}, {422, "", model.ErrInvalidRequest},
		{200, `{"code":403,"message":"controlled-private"}`, model.ErrProtocol},
		{200, `{"code":200,"data":{"source":"em_gn","code":"BK0123","total":0,"rows":[]}}`, model.ErrNotCovered},
		{200, `{"code":200,"data":{"source":"em","code":"BK0123","total":0,"rows":[]}}`, model.ErrProtocol},
	} {
		c := source(t, ts.ConceptFlows, q, tc.status, tc.body)
		if _, err := gc.Query(t.Context(), c, ts.ConceptFlowEndpoint(), sel, q); !errors.Is(err, tc.want) || strings.Contains(err.Error(), key) {
			t.Errorf("%d %v %v", tc.status, tc.want, err)
		}
	}
}

func TestEffectiveRange(t *testing.T) {
	for _, q := range []ts.FlowQuery{
		{Day: "2014-08-24", System: ts.EMConcept, Code: "bk0800"},
		{Day: "2024-09-09", System: ts.THSConcept, Code: "885311.TI"},
	} {
		c := source(t, ts.ConceptFlows, q, 200, "")
		if _, err := gc.Query(t.Context(), c, ts.ConceptFlowEndpoint(), sel, q); !errors.Is(err, model.ErrNotCovered) {
			t.Fatal(q, err)
		}
		q.Day = day
		if err := gc.Check(c, ts.ConceptFlowEndpoint(), sel, q); err != nil {
			t.Fatal(q, err)
		}
	}
}
