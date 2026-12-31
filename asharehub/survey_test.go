package asharehub_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/asharehub"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
)

var selectHub = guanchao.Selection{Source: asharehub.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
var request = asharehub.SurveyQuery{DayQuery: asharehub.DayQuery{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "301177"}, Day: "2025-08-29", Limit: 5, MaxPages: 3}}

const event = `[{"event_id":"e1","symbol":"301177.SZ","surv_date":"20250829","name":"甲","rece_mode":"电话","participant_count":2,"content":"样例纪要","comp_rece":"不展示人员"}]`
const people = `[{"event_id":"e1","symbol":"301177.SZ","surv_date":"20250829","participant_id":"a","rece_org":"同名机构","fund_visitors":"不展示人员"},{"event_id":"e1","symbol":"301177.SZ","surv_date":"20250829","participant_id":"b","rece_org":"同名机构"}]`

type inspect func(*http.Request) (*http.Response, error)

func (f inspect) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(s string) providertest.Reply {
	return providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: s}
}
func client(t *testing.T, tr http.RoundTripper, minutes bool, products ...asharehub.Product) *guanchao.Client {
	t.Helper()
	cfg := asharehub.Config{Transport: tr, Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: "synthetic"}, nil), AllowMinutes: minutes, Products: products}
	c, err := asharehub.NewClient(cfg, guanchao.WithEnvironment(guanchao.Server))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSurveyAndParticipants(t *testing.T) {
	recorder := providertest.NewRecorder(time.Time{}, reply(event), reply(people))
	check := inspect(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "asharehub.com" || r.Header.Get("X-API-Key") != "synthetic" || strings.Contains(r.URL.String(), "synthetic") ||
			q.Get("symbol") != "301177.SZ" || q.Get("start_date") != "20250829" || q.Get("end_date") != "20250829" || q.Get("offset") != "0" {
			t.Fatal("请求越界")
		}
		switch r.URL.Path {
		case "/v2/research/institutional-surveys":
			if q.Has("event_id") || q.Get("include_content") != "true" {
				t.Fatal("活动参数")
			}
		case "/v2/research/survey-participants":
			if q.Get("event_id") != "e1" || q.Has("include_content") {
				t.Fatal("参与参数")
			}
		default:
			t.Fatal("路径")
		}
		return recorder.RoundTrip(r)
	})
	c := client(t, check, true, asharehub.InstitutionalSurveys, asharehub.SurveyParticipants)
	q := request
	q.IncludeContent = true
	res, err := guanchao.Query(t.Context(), c, asharehub.SurveyEndpoint(), selectHub, q)
	if err != nil || len(res.Records) != 1 || res.Meta.Collected == nil {
		t.Fatal(res, err)
	}
	s := res.Records[0].Value
	if text, err := s.Minutes(); err != nil || text != "样例纪要" || s.Method != "电话" || s.Received.Time().IsZero() || s.ParticipantCount == nil || *s.ParticipantCount != 2 {
		t.Fatal(s, err)
	}
	pq := s.ParticipantQuery(10, 1)
	*s.ParticipantCount = 1
	result, err := guanchao.Query(t.Context(), c, asharehub.ParticipantEndpoint(), selectHub, pq)
	if err != nil || len(result.Records) != 2 || result.Records[0].Value.Organization != "同名机构" || result.Records[1].Value.ParticipantID != "b" {
		t.Fatal(result, err)
	}
	raw, err := json.Marshal([]any{res, result})
	if err != nil || strings.Contains(string(raw), "不展示人员") || strings.Contains(string(raw)+fmt.Sprintf("%#v", s), "样例纪要") {
		t.Fatal("正文或人员外泄")
	}
	if json.Unmarshal([]byte(`{"EventID":"e2"}`), &s) != nil {
		t.Fatal("回读")
	}
	if _, err = s.Minutes(); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("复用旧稿")
	}
}

func TestSurveyAccess(t *testing.T) {
	rec := providertest.NewRecorder(time.Time{}, reply(event))
	c := client(t, rec, false, asharehub.InstitutionalSurveys)
	q := request
	q.IncludeContent = true
	if _, err := guanchao.Query(t.Context(), c, asharehub.SurveyEndpoint(), selectHub, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	q.Limit = 21
	if _, err := guanchao.Query(t.Context(), c, asharehub.SurveyEndpoint(), selectHub, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	pq := asharehub.ParticipantQuery{DayQuery: request.DayQuery, EventID: "e1"}
	if _, err := guanchao.Query(t.Context(), c, asharehub.ParticipantEndpoint(), selectHub, pq); !errors.Is(err, model.ErrUnsupported) || len(rec.Calls()) != 0 {
		t.Fatal(err)
	}
	res, err := guanchao.Query(t.Context(), c, asharehub.SurveyEndpoint(), selectHub, request)
	if err != nil || len(res.Records) != 1 {
		t.Fatal(err)
	}
	if _, err := res.Records[0].Value.Minutes(); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("越权接收")
	}
}

func TestSurveyStops(t *testing.T) {
	for _, tc := range []struct {
		next  providertest.Reply
		want  error
		calls int
	}{
		{providertest.Reply{Status: 403}, model.ErrUnauthorized, 2},
		{providertest.Reply{Status: 429}, model.ErrRateLimited, 2},
		{reply(event), guanchao.ErrSnapshotChanged, 2},
		{reply("[]"), asharehub.ErrUnversionedPages, 2},
		{reply("[]"), guanchao.ErrPageLimit, 1},
	} {
		q := request
		q.Limit = 1
		if tc.calls == 1 {
			q.MaxPages = 1
		}
		rec := providertest.NewRecorder(time.Time{}, reply(event), tc.next)
		c := client(t, rec, false, asharehub.InstitutionalSurveys)
		res, err := guanchao.Query(t.Context(), c, asharehub.SurveyEndpoint(), selectHub, q)
		if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(rec.Calls()) != tc.calls || len(res.Records) != 1 {
			t.Fatalf("%v %v %v", tc.want, res, err)
		}
	}
}

func TestSurveyEmptyOrMissing(t *testing.T) {
	rec := providertest.NewRecorder(time.Time{}, reply("[]"), reply("null"),
		reply(strings.Replace(event, "样例纪要", "<html>login</html>", 1)),
		reply(strings.Replace(people, "同名机构", "", 1)),
		reply(strings.Replace(people, "e1", "wrong", 1)), reply("[]"))
	c := client(t, rec, true, asharehub.InstitutionalSurveys, asharehub.SurveyParticipants)
	q := request
	q.IncludeContent = true
	ep := asharehub.SurveyEndpoint()
	if r, err := guanchao.Query(t.Context(), c, ep, selectHub, q); err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
	if r, err := guanchao.Query(t.Context(), c, ep, selectHub, q); !errors.Is(err, model.ErrProtocol) || r.Empty() {
		t.Fatal(r, err)
	}
	r, err := guanchao.Query(t.Context(), c, ep, selectHub, q)
	if !errors.Is(err, content.ErrHTML) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	pq := r.Records[0].Value.ParticipantQuery(10, 1)
	p := asharehub.ParticipantEndpoint()
	if rows, err := guanchao.Query(t.Context(), c, p, selectHub, pq); !errors.Is(err, model.ErrNotCovered) || len(rows.Records) != 2 || rows.Records[0].Value.Organization != "" {
		t.Fatal(rows, err)
	}
	if rows, err := guanchao.Query(t.Context(), c, p, selectHub, pq); !errors.Is(err, model.ErrProtocol) || len(rows.Records) != 1 || rows.Records[0].Value.ParticipantID != "b" {
		t.Fatal(rows, err)
	}
	if rows, err := guanchao.Query(t.Context(), c, p, selectHub, pq); !errors.Is(err, guanchao.ErrTruncated) || rows.Empty() {
		t.Fatal(rows, err)
	}
}

func TestProductsShareBudget(t *testing.T) {
	rec := providertest.NewRecorder(time.Time{}, reply(event))
	cfg := asharehub.Config{Transport: rec, Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: "test"}, nil), Products: []asharehub.Product{asharehub.InstitutionalSurveys, asharehub.SurveyParticipants}, Windows: []guanchao.HTTPWindow{{Requests: 1, Period: time.Hour}}}
	c, err := asharehub.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	res, err := guanchao.Query(t.Context(), c, asharehub.SurveyEndpoint(), selectHub, request)
	if err != nil || len(res.Records) != 1 {
		t.Fatal(err)
	}
	pq := res.Records[0].Value.ParticipantQuery(2, 1)
	if _, err = guanchao.Query(t.Context(), c, asharehub.ParticipantEndpoint(), selectHub, pq); !errors.Is(err, model.ErrRateLimited) || len(rec.Calls()) != 1 {
		t.Fatal(err)
	}
}
