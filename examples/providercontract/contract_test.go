// 本包只依赖公开 API。所有响应均为自建合成协议，不代表任何真实供应商。
package providercontract_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
)

const source = "example-feed"

var instrument = model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}

func describe(id model.InstrumentID) (guanchao.Scope, error) {
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "day"}, id.Validate()
}

var endpoint = guanchao.NewEndpoint[model.InstrumentID, model.Value]("sample.close", describe)

type feed struct{}

func (feed) FetchPage(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[model.Value], error) {
	var page guanchao.Page[model.Value]
	params := url.Values{"code": {id.Code}, "cursor": {cursor}}
	response, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: "https://example.invalid/close?" + params.Encode()})
	if err != nil {
		return page, err
	}
	var wire struct {
		Rows []struct {
			Close *string
			Unit  string
		}
		Next string
	}
	if err := json.Unmarshal(response.Body, &wire); err != nil {
		return page, model.ErrParse
	}
	// 缺少 rows 或得到 null 并不等于上游明确返回空数组。
	if wire.Rows == nil {
		return page, model.ErrProtocol
	}
	result := model.Result[model.Value]{Completeness: model.Complete, Meta: model.Provenance{
		Source: source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: id.Market},
	}}
	for _, row := range wire.Rows {
		if row.Close == nil || row.Unit != "CNY" {
			return page, model.ErrData
		}
		price, err := model.ParseValue(*row.Close, model.UnitCurrency, model.CurrencyCNY)
		if err != nil {
			return page, model.ErrParse
		}
		if price.Number == nil {
			return page, model.ErrData
		}
		result.Records = append(result.Records, model.Record[model.Value]{Value: price})
	}
	return guanchao.Page[model.Value]{Result: result, Next: wire.Next}, nil
}

type testCase = providertest.Case[model.InstrumentID, model.Value]

func suite(p guanchao.Provider[model.InstrumentID, model.Value]) providertest.Suite[model.InstrumentID, model.Value] {
	return providertest.Suite[model.InstrumentID, model.Value]{
		Endpoint: endpoint, Selection: guanchao.Selection{Source: source, Method: model.MethodOnline},
		Setup: func(r *providertest.Recorder) (*guanchao.Client, error) {
			client := guanchao.NewClient(guanchao.WithHTTP(guanchao.HTTPConfig{
				Source: source, Origin: "https://example.invalid", Transport: r,
			}))
			scope, err := describe(instrument)
			if err != nil {
				return nil, err
			}
			return client, guanchao.Register(client, endpoint, source, model.MethodOnline, []guanchao.Scope{scope}, p)
		},
	}
}

func ok(body string) []providertest.Reply {
	return []providertest.Reply{{Status: http.StatusOK, Body: body}}
}

func missingClose() testCase {
	return testCase{Name: "missing-close", Request: instrument, Stage: "normalize", Field: "close",
		Replies: ok(`{"rows":[{"unit":"CNY"}]}`), WantError: model.ErrData}
}

func TestContract(t *testing.T) {
	cases := []testCase{
		{Name: "zero-with-extra", Request: instrument, Field: "close", Replies: ok(`{"rows":[{"close":"0","unit":"CNY","note":null,"new":1}]}`), WantState: model.Complete, WantRows: 1,
			Inspect: func(result model.Result[model.Value], _ error) error {
				v := result.Records[0].Value
				if v.Currency != model.CurrencyCNY || v.Unit != model.UnitCurrency || v.Number == nil || v.Number.String() != "0" {
					return model.ErrData
				}
				return nil
			}},
		{Name: "empty", Request: instrument, Replies: ok(`{"rows":[]}`), WantState: model.Complete},
		{Name: "html", Request: instrument, Stage: "decode", Replies: ok("<html>denied</html>"), WantError: model.ErrParse},
		{Name: "error-page", Request: instrument, Stage: "decode", Field: "rows", Replies: ok(`{"error":"temporarily unavailable"}`), WantError: model.ErrProtocol},
		{Name: "denied", Request: instrument, Replies: []providertest.Reply{{Status: 403}}, WantError: model.ErrUnauthorized},
		{Name: "limited", Request: instrument, Replies: []providertest.Reply{{Status: 429}}, WantError: model.ErrRateLimited},
		missingClose(),
		{Name: "changed-unit", Request: instrument, Stage: "normalize", Field: "unit", Replies: ok(`{"rows":[{"close":"125","unit":"cent"}]}`), WantError: model.ErrData},
		{Name: "interrupted", Request: instrument, Stage: "page", Field: "next", Replies: []providertest.Reply{
			{Status: 200, Body: `{"rows":[{"close":"1.25","unit":"CNY"}],"next":"p2"}`},
			{Err: io.ErrUnexpectedEOF},
		}, WantError: model.ErrTransport, WantState: model.Partial, WantRows: 1,
			Inspect: func(result model.Result[model.Value], err error) error {
				if !errors.Is(err, model.ErrPartial) || len(result.Failures) != 1 || !errors.Is(result.Failures[0].Err, model.ErrTransport) {
					return model.ErrData
				}
				return nil
			}},
	}
	if err := suite(feed{}).Run(context.Background(), cases...); err != nil {
		t.Fatal(err)
	}
}

// faulty 仅用于反例。它故意把字段错误当作空结果。
type faulty struct{ feed }

func (p faulty) FetchPage(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[model.Value], error) {
	page, err := p.feed.FetchPage(ctx, id, cursor)
	if errors.Is(err, model.ErrData) {
		page.Result.Completeness = model.Complete
		page.Result.Meta = model.Provenance{Source: source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: id.Market}}
		return page, nil
	}
	return page, err
}

func TestDetectBrokenProvider(t *testing.T) {
	err := suite(faulty{}).Run(context.Background(), missingClose())
	var v *providertest.Violation
	if !errors.As(err, &v) || v.Source != source || v.Stage != "normalize" || v.Field != "close" {
		t.Fatalf("未定位缺失字段: %v", err)
	}
	t.Log(v)
}

func TestWithoutLiveCredentials(t *testing.T) {
	_, err := suite(feed{}).RunLive(context.Background(), nil, instrument)
	if !errors.Is(err, providertest.ErrNotRun) {
		t.Fatal("真实条件缺失时未标明未执行")
	}
}
