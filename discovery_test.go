package guanchao_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestDiscoverBeforeDispatch(t *testing.T) {
	c := guanchao.NewClient(guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled))
	q := sampleRequest()
	scope, _ := dailyScope(q)
	week, other := scope, scope
	week.Granularity, other.Venue = "week", "XSHG"
	rt := new(countingTransport)
	s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	p := onlineDaily{rt}
	if err := guanchao.RegisterFor(c, sampleDaily, s.Source, s.Method, []guanchao.Scope{scope}, p, guanchao.Server|guanchao.Scheduled); err != nil {
		t.Fatal(err)
	}
	if err := guanchao.RegisterFor(c, sampleDaily, s.Source, s.Method, []guanchao.Scope{other, week}, p, guanchao.Server); err != nil {
		t.Fatal(err)
	}
	choices := c.Discover(s)
	if len(choices) != 3 {
		t.Fatal(choices)
	}
	for _, o := range choices {
		allowed := o.Scope.Venue == scope.Venue && o.Scope.Granularity == scope.Granularity
		if (o.Err == nil) != allowed {
			t.Fatalf("scope=%v err=%v", o.Scope, o.Err)
		}
		o.Scope.Dates.Start = "2024-04-03"
	}
	if err := guanchao.Check(c, sampleDaily, s, q); err != nil {
		t.Fatal(err)
	}
	for _, req := range []dailyRequest{{ID: q.ID, Dates: q.Dates, Period: "week"}, {ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}, Dates: q.Dates, Period: "day"}} {
		if _, err := guanchao.Query(t.Context(), c, sampleDaily, s, req); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal(err)
		}
	}
	out := q
	out.Dates.End = "2024-04-04"
	if err := guanchao.Check(c, sampleDaily, s, out); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := guanchao.Query(ctx, c, sampleDaily, s, q); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if rt.requests.Load() != 0 {
		t.Fatal("预检或拒绝请求读取了来源")
	}
	if r, err := guanchao.Query(t.Context(), c, sampleDaily, s, q); err != nil || len(r.Records) != 1 || rt.requests.Load() != 1 {
		t.Fatal(err, r)
	}
}

func TestDiscoverReportsAdmission(t *testing.T) {
	c := guanchao.NewClient()
	scope, _ := dailyScope(sampleRequest())
	rt := new(countingTransport)
	p := onlineDaily{rt}
	for _, tc := range []struct {
		source string
		use    admission.Use
		want   error
	}{
		{"longbridge", admission.PersonalResearch, admission.ErrPending},
		{"moneytree", "", model.ErrUnauthorized},
		{"tickflow", admission.PersonalResearch, nil},
	} {
		s := guanchao.Selection{Source: tc.source, Method: model.MethodOnline, Use: tc.use}
		if err := guanchao.Register(c, sampleDaily, s.Source, s.Method, []guanchao.Scope{scope}, builtin.Bind(s.Source, s.Method, p.FetchPage)); err != nil {
			t.Fatal(err)
		}
		offers := c.Discover(s)
		if len(offers) != 1 || !errors.Is(offers[0].Err, tc.want) || !errors.Is(guanchao.Check(c, sampleDaily, s, sampleRequest()), tc.want) {
			t.Fatal(tc.source, offers)
		}
	}
	if rt.requests.Load() != 0 {
		t.Fatal("发现时读取了来源")
	}
}
