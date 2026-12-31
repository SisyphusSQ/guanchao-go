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

// 测试内部接线。没有使用真实行情账号、日历文件或外部服务。
func TestBuiltinAdmissionPrecedesTransport(t *testing.T) {
	q := sampleRequest()
	scope, err := dailyScope(q)
	if err != nil {
		t.Fatal(err)
	}
	rt := new(countingTransport)
	p := onlineDaily{rt}
	c := guanchao.NewClient()
	for _, tc := range []struct {
		source string
		reason error
	}{
		{"tushare", admission.ErrSuspended},
		{"longbridge", admission.ErrPending},
		{"s15", admission.ErrUnregistered},
	} {
		bound := builtin.Bind(tc.source, model.MethodOnline, p.FetchPage)
		selection := guanchao.Selection{Source: tc.source, Method: model.MethodOnline}
		if err := guanchao.Register(c, sampleDaily, tc.source, selection.Method, []guanchao.Scope{scope}, bound); err != nil {
			t.Fatal(err)
		}
		_, err := guanchao.Query(context.Background(), c, sampleDaily, selection, q)
		if !errors.Is(err, model.ErrUnsupported) || !errors.Is(err, tc.reason) {
			t.Fatalf("%s: %v", tc.source, err)
		}
	}
	if rt.requests.Load() != 0 {
		t.Fatalf("blocked online sources made %d requests", rt.requests.Load())
	}
}

func TestExternalProviderCannotClaimBuiltinIdentity(t *testing.T) {
	scope, err := dailyScope(sampleRequest())
	if err != nil {
		t.Fatal(err)
	}
	rt := new(countingTransport)
	custom := onlineDaily{rt}
	bound := builtin.Bind("s15", model.MethodFile, custom.FetchPage)
	type embedded struct {
		guanchao.Provider[dailyRequest, dailySample]
	}
	for _, tc := range []struct {
		source string
		method model.Method
		p      guanchao.Provider[dailyRequest, dailySample]
	}{
		{"s15", model.MethodFile, custom},
		{"moneytree", model.MethodOnline, custom},
		{"tickflow", model.MethodOnline, custom},
		{"SH1", model.MethodCustom, custom},
		{"S15", model.MethodCustom, custom},
		{"S05", model.MethodCustom, custom},
		{"s15", model.MethodFile, embedded{bound}},
		{"s14", model.MethodFile, bound},
		{"s15", model.MethodOnline, bound},
		{"outside", model.MethodFile, bound},
	} {
		c := guanchao.NewClient(guanchao.WithCatalog(admission.Catalog{}))
		err := guanchao.Register(c, sampleDaily, tc.source, tc.method, []guanchao.Scope{scope}, tc.p)
		if !errors.Is(err, model.ErrUnsupported) || len(c.Capabilities(tc.source)) != 0 {
			t.Errorf("accepted false identity %s %s: %v", tc.source, tc.method, err)
		}
	}
	if rt.requests.Load() != 0 {
		t.Fatal("identity check invoked provider")
	}
}

func TestCalendarAdmissionHonorsExactPathAndUse(t *testing.T) {
	const name = "calendar.sessions"
	calendar := guanchao.NewEndpoint[model.Venue, model.Date](name, func(venue model.Venue) (guanchao.Scope, error) {
		return guanchao.Scope{Market: "CN", Venue: venue, Granularity: "day"}, nil
	})
	path := admission.Path{Source: "s14", Market: "CN", Venue: model.VenueXSHG, Capability: name, Granularity: "day", Mode: admission.File}
	catalog, err := admission.Builtin().Disable(path, "fixture-revision", "合成停用场景")
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient(guanchao.WithCatalog(catalog))
	reads := map[string]int{}
	for source, venue := range map[string]model.Venue{"s14": model.VenueXSHG, "s15": model.VenueXSHE} {
		fetch := func(_ context.Context, _ model.Venue, _ string) (guanchao.Page[model.Date], error) {
			reads[source]++
			return guanchao.Page[model.Date]{Result: model.Result[model.Date]{
				Completeness: model.Complete, Records: []model.Record[model.Date]{{Value: "2024-04-01"}},
				Meta: model.Provenance{Source: source, Method: model.MethodFile, Coverage: model.Coverage{Market: "CN"},
					Origin: model.OriginRaw, Precision: model.PrecisionDate},
			}}, nil
		}
		scope := guanchao.Scope{Market: "CN", Venue: venue, Granularity: "day"}
		p := builtin.Bind(source, model.MethodFile, fetch)
		if err := guanchao.Register(c, calendar, source, model.MethodFile, []guanchao.Scope{scope}, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		source string
		venue  model.Venue
		use    admission.Use
		reason error
	}{
		{"s14", model.VenueXSHG, admission.PersonalCalendar, admission.ErrSuspended},
		{"s15", model.VenueXSHE, "", admission.ErrConditions},
		{"s15", model.VenueXSHE, admission.OwnInputs, admission.ErrConditions},
		{"s15", model.VenueXSHG, admission.PersonalCalendar, admission.ErrUnregistered},
	} {
		s := guanchao.Selection{Source: tc.source, Method: model.MethodFile, Use: tc.use}
		if _, err := guanchao.Query(context.Background(), c, calendar, s, tc.venue); !errors.Is(err, tc.reason) {
			t.Errorf("%s %s: %v", tc.source, tc.venue, err)
		}
	}
	if len(reads) != 0 {
		t.Fatalf("rejected paths reached provider: %v", reads)
	}
	s := guanchao.Selection{Source: "s15", Method: model.MethodFile, Use: admission.PersonalCalendar}
	got, err := guanchao.Query(context.Background(), c, calendar, s, model.VenueXSHE)
	if err != nil || len(got.Records) != 1 || got.Meta.Source != "s15" || reads["s15"] != 1 || reads["s14"] != 0 {
		t.Fatalf("allowed path: %v, %v, reads=%v", got, err, reads)
	}
}
