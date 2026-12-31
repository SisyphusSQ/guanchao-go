package guanchao_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 下列类型只用于验证外部适配器的不同来源布局，不代表真实行情。
type dailyRequest struct {
	ID     model.InstrumentID
	Dates  model.DateRange
	Period string
}

type dailySample struct {
	ID    model.InstrumentID
	Close model.Decimal
}

func sampleRequest() dailyRequest {
	return dailyRequest{
		ID:    model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"},
		Dates: model.DateRange{Start: "2024-04-01", End: "2024-04-03"}, Period: "day",
	}
}

func dailyScope(q dailyRequest) (guanchao.Scope, error) {
	if err := q.ID.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{
		Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: q.Period, Dates: &q.Dates,
	}, nil
}

var sampleDaily = guanchao.NewEndpoint[dailyRequest, dailySample]("stock.daily", dailyScope)

func samplePage(q dailyRequest, source string, method model.Method, close model.Decimal) guanchao.Page[dailySample] {
	return guanchao.Page[dailySample]{Result: model.Result[dailySample]{
		Completeness: model.Complete,
		Meta: model.Provenance{
			Source: source, Method: method, Origin: model.OriginRaw, Precision: model.PrecisionDate,
			Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates},
		},
		Records: []model.Record[dailySample]{{Value: dailySample{ID: q.ID, Close: close}}},
	}}
}

type localDaily map[model.InstrumentID]int64

func (p localDaily) FetchPage(_ context.Context, q dailyRequest, _ string) (guanchao.Page[dailySample], error) {
	return samplePage(q, "archive", model.MethodFile, model.DecimalFromInt(p[q.ID])), nil
}

// 只接收 GET，返回合成字段；不连接任何网络。
type countingTransport struct{ requests atomic.Int32 }

func (rt *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.requests.Add(1)
	if req.Method != http.MethodGet || req.Context().Err() != nil || req.URL.Query().Get("code") != "000001" {
		return nil, model.ErrInvalidRequest
	}
	return &http.Response{
		StatusCode: http.StatusOK, Header: make(http.Header),
		Body: io.NopCloser(strings.NewReader(`{"close_price":"12.30"}`)),
	}, nil
}

type onlineDaily struct{ transport *countingTransport }

func (p onlineDaily) FetchPage(ctx context.Context, q dailyRequest, _ string) (guanchao.Page[dailySample], error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://example.invalid/daily?code="+url.QueryEscape(q.ID.Code), nil)
	if err != nil {
		return guanchao.Page[dailySample]{}, err
	}
	resp, err := p.transport.RoundTrip(req)
	if err != nil {
		return guanchao.Page[dailySample]{}, err
	}
	defer resp.Body.Close()
	var row struct {
		Close model.Decimal `json:"close_price"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&row); err != nil {
		return guanchao.Page[dailySample]{}, model.NewError(model.ErrParse, err)
	}
	return samplePage(q, "feed", model.MethodOnline, row.Close), nil
}

func TestExplicitProviderSelection(t *testing.T) {
	for _, reversed := range []bool{false, true} {
		t.Run(fmt.Sprintf("reversed=%t", reversed), func(t *testing.T) {
			c := guanchao.NewClient()
			q := sampleRequest()
			scope, err := dailyScope(q)
			if err != nil {
				t.Fatal(err)
			}
			rt := new(countingTransport)
			choices := []struct {
				selection guanchao.Selection
				provider  guanchao.Provider[dailyRequest, dailySample]
				want      string
			}{
				{guanchao.Selection{Source: "archive", Method: model.MethodFile}, localDaily{q.ID: 9}, "9"},
				{guanchao.Selection{Source: "feed", Method: model.MethodOnline}, onlineDaily{rt}, "12.30"},
			}
			if reversed {
				choices[0], choices[1] = choices[1], choices[0]
			}
			for _, choice := range choices {
				s := choice.selection
				if err := guanchao.Register(c, sampleDaily, s.Source, s.Method, []guanchao.Scope{scope}, choice.provider); err != nil {
					t.Fatal(err)
				}
			}
			scope.Dates.Start = "2024-04-02"
			for _, choice := range choices {
				s := choice.selection
				caps := c.Capabilities(s.Source)
				if len(caps) != 1 || caps[0].Name != "stock.daily" || caps[0].Builtin || caps[0].Scope.Dates.Start != q.Dates.Start {
					t.Fatalf("unexpected capabilities: %+v", caps)
				}
				caps[0].Scope.Dates.End = "2024-04-02"
				if err := guanchao.Check(c, sampleDaily, s, q); err != nil {
					t.Fatal(err)
				}
				result, err := guanchao.Query(context.Background(), c, sampleDaily, s, q)
				if err != nil || len(result.Records) != 1 || result.Records[0].Value.ID != q.ID ||
					result.Records[0].Value.Close.String() != choice.want || result.Meta.Source != s.Source {
					t.Fatalf("selection %v: %v, %v", s, result, err)
				}
			}
			if rt.requests.Load() != 1 {
				t.Fatalf("expected exactly one read, got %d", rt.requests.Load())
			}
		})
	}
}

func TestRejectedDispatchNeverReads(t *testing.T) {
	c := guanchao.NewClient()
	rt := new(countingTransport)
	q := sampleRequest()
	scope, err := dailyScope(q)
	if err != nil {
		t.Fatal(err)
	}
	s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	if err := guanchao.Register(c, sampleDaily, s.Source, s.Method, []guanchao.Scope{scope}, onlineDaily{rt}); err != nil {
		t.Fatal(err)
	}
	foreign, minute, index, late, invalid := q, q, q, q, q
	foreign.ID.Market, foreign.ID.Venue = "ZZ", "XDEMO"
	minute.Period = "minute"
	index.ID.Asset = "index"
	late.Dates.End = "2024-04-04"
	invalid.ID.Market = "US"
	other := guanchao.NewEndpoint[dailyRequest, dailySample]("stock.daily", func(dailyRequest) (guanchao.Scope, error) {
		return scope, nil
	})
	for _, tc := range []struct {
		name string
		ep   *guanchao.Endpoint[dailyRequest, dailySample]
		s    guanchao.Selection
		q    dailyRequest
		want error
	}{
		{"market", sampleDaily, s, foreign, model.ErrUnsupported},
		{"period", sampleDaily, s, minute, model.ErrUnsupported},
		{"asset", sampleDaily, s, index, model.ErrUnsupported},
		{"dates", sampleDaily, s, late, model.ErrNotCovered},
		{"invalid", sampleDaily, s, invalid, model.ErrInvalidRequest},
		{"same name", other, s, foreign, model.ErrUnsupported},
		{"unknown", sampleDaily, guanchao.Selection{Source: "unknown", Method: s.Method}, q, model.ErrUnsupported},
		{"mode", sampleDaily, guanchao.Selection{Source: s.Source, Method: model.MethodFile}, q, model.ErrUnsupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := guanchao.Query(context.Background(), c, tc.ep, tc.s, tc.q); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	if _, err := guanchao.Query(context.Background(), guanchao.NewClient(), sampleDaily, s, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("registration leaked to another client: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := guanchao.QueryPage(ctx, c, sampleDaily, s, q, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled query: %v", err)
	}
	if rt.requests.Load() != 0 {
		t.Fatalf("%d requests reached transport", rt.requests.Load())
	}
}

func TestConcurrentProviderRegistrationAndReads(t *testing.T) {
	c := guanchao.NewClient()
	q := sampleRequest()
	scope, err := dailyScope(q)
	if err != nil {
		t.Fatal(err)
	}
	rt := new(countingTransport)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			source := fmt.Sprintf("feed-%d", i)
			if err := guanchao.Register(c, sampleDaily, source, model.MethodOnline, []guanchao.Scope{scope}, onlineDaily{rt}); err != nil {
				t.Error(err)
				return
			}
			if err := guanchao.Check(c, sampleDaily, guanchao.Selection{Source: source, Method: model.MethodOnline}, q); err != nil {
				t.Error(err)
			}
			if len(c.Capabilities(source)) != 1 {
				t.Errorf("missing registration %s", source)
			}
		}()
	}
	wg.Wait()
	if rt.requests.Load() != 0 {
		t.Fatal("capability discovery invoked provider")
	}
}

func TestRegisterScopesAtomically(t *testing.T) {
	c := guanchao.NewClient()
	scope, err := dailyScope(sampleRequest())
	if err != nil {
		t.Fatal(err)
	}
	invalid := scope
	invalid.Market = "US"
	provider := onlineDaily{new(countingTransport)}
	if err := guanchao.Register(c, sampleDaily, "feed", model.MethodOnline, []guanchao.Scope{scope, invalid}, provider); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("inconsistent market and venue: %v", err)
	}
	if len(c.Capabilities("feed")) != 0 {
		t.Fatal("part of an invalid declaration was registered")
	}
	if err := guanchao.Register(c, sampleDaily, "feed", model.MethodOnline, []guanchao.Scope{scope}, provider); err != nil {
		t.Fatal(err)
	}
	other := scope
	other.Venue = model.VenueBJSE
	if err := guanchao.Register(c, sampleDaily, "feed", model.MethodOnline, []guanchao.Scope{other, scope}, provider); !errors.Is(err, model.ErrInvalidRequest) || len(c.Capabilities("feed")) != 1 {
		t.Fatalf("duplicate declaration was not atomic: %v", err)
	}
}

func TestEndpointCannotReplaceIdentityDuringValidation(t *testing.T) {
	c := guanchao.NewClient()
	q := sampleRequest()
	scope, err := dailyScope(q)
	if err != nil {
		t.Fatal(err)
	}
	rt := new(countingTransport)
	s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	if err := guanchao.Register(c, sampleDaily, s.Source, s.Method, []guanchao.Scope{scope}, onlineDaily{rt}); err != nil {
		t.Fatal(err)
	}

	var other *guanchao.Endpoint[dailyRequest, dailySample]
	other = guanchao.NewEndpoint[dailyRequest, dailySample]("stock.daily", func(dailyRequest) (guanchao.Scope, error) {
		*other = *sampleDaily
		return scope, nil
	})
	q.ID.Market, q.ID.Venue = "ZZ", "XDEMO"
	_, err = guanchao.Query(context.Background(), c, other, s, q)
	if !errors.Is(err, model.ErrUnsupported) || rt.requests.Load() != 0 {
		t.Fatalf("changed endpoint reached provider, err=%v count=%d", err, rt.requests.Load())
	}
}
