// 演示按显式策略切换来源，并把独立对照组和最终来源逐字段比较。
// 协议、账号、价格和响应全部为本地合成数据。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
)

type request struct {
	ID    model.InstrumentID
	Dates model.DateRange
}

var sample = request{
	ID:    model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"},
	Dates: model.DateRange{Start: "2024-04-01", End: "2024-04-02"},
}

func describe(q request) (guanchao.Scope, error) {
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset,
		Granularity: "day", Dates: &q.Dates}, q.ID.Validate()
}

var daily = guanchao.NewEndpoint[request, guanchao.Observation]("example.daily", describe)

func contract() guanchao.SourceContract {
	limit := 5 * time.Minute
	return guanchao.SourceContract{Definition: "close.v1", Basis: "unadjusted", Delay: &limit,
		Fields: map[string]guanchao.FieldUnit{"close": {Unit: model.UnitCurrency, Currency: model.CurrencyCNY}}}
}

type feed string

func (f feed) selection() guanchao.Selection {
	return guanchao.Selection{Source: string(f), Method: model.MethodOnline}
}

func (f feed) origin() string { return "https://" + string(f) + ".invalid" }

// 合成协议只提供最新视图下的未复权收盘价。
func (f feed) SourceContract(request) (guanchao.SourceContract, error) { return contract(), nil }

func (f feed) FetchPage(ctx context.Context, q request, cursor string) (guanchao.Page[guanchao.Observation], error) {
	var page guanchao.Page[guanchao.Observation]
	params := url.Values{"code": {q.ID.Code}, "start": {string(q.Dates.Start)}, "end": {string(q.Dates.End)}, "cursor": {cursor}}
	response, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{
		Method: http.MethodGet, URL: f.origin() + "/close?" + params.Encode(), RequireAuth: true, Repeatable: true,
	})
	if err != nil {
		return page, err
	}
	var wire struct {
		Rows []struct {
			Date  model.Date
			Close *string
			Unit  model.Unit
		}
		Next  string
		Delay string
	}
	if err := json.Unmarshal(response.Body, &wire); err != nil {
		return page, model.ErrParse
	}
	if wire.Rows == nil {
		return page, model.ErrProtocol
	}
	result := model.Result[guanchao.Observation]{Completeness: model.Complete, Meta: model.Provenance{
		Source: string(f), Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates},
	}}
	// 只记录本页明确报告的延迟，不能将约定上限充当实测值。
	if wire.Delay != "" {
		delay, err := time.ParseDuration(wire.Delay)
		if err != nil || delay < 0 {
			return page, model.ErrData
		}
		result.Meta.Delay = &delay
	}
	for _, r := range wire.Rows {
		if !q.Dates.Contains(r.Date) || r.Close == nil || (r.Unit != model.UnitCurrency && r.Unit != model.UnitCent) {
			return page, model.ErrData
		}
		v, err := model.ParseValue(*r.Close, r.Unit, model.CurrencyCNY)
		if err != nil || v.Number == nil {
			return page, model.ErrData
		}
		result.Records = append(result.Records, model.Record[guanchao.Observation]{Value: guanchao.Observation{
			ID: q.ID, Date: r.Date, Field: "close", Value: v,
		}})
	}
	return guanchao.Page[guanchao.Observation]{Result: result, Next: wire.Next}, nil
}

const (
	primary feed = "primary"
	standby feed = "standby"
	control feed = "control"
)

type input struct {
	source   feed
	recorder *providertest.Recorder
}

// 合成传输逐次核对账号和来源，验证后只交给内存中的 Recorder。
type localTransport struct {
	account string
	input
}

func (t localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Authorization") != "Example "+t.account+"-"+string(t.source) || "https://"+r.Host != t.source.origin() {
		return nil, model.ErrUnauthorized
	}
	return t.recorder.RoundTrip(r)
}

func client(account string, inputs ...input) (*guanchao.Client, error) {
	var options []guanchao.Option
	for _, in := range inputs {
		options = append(options, guanchao.WithHTTP(guanchao.HTTPConfig{
			Source: string(in.source), Origin: in.source.origin(), Transport: localTransport{account, in}, Clock: in.recorder,
			Policy: guanchao.HTTPPolicy{MaxAttempts: 2, Backoff: time.Second},
			Credentials: func(context.Context, guanchao.HTTPRequest) (http.Header, error) {
				return http.Header{"Authorization": {"Example " + account + "-" + string(in.source)}}, nil
			},
		}))
	}
	c := guanchao.NewClient(options...)
	scope, err := describe(sample)
	if err != nil {
		return nil, err
	}
	for _, in := range inputs {
		if err := guanchao.Register(c, daily, string(in.source), model.MethodOnline, []guanchao.Scope{scope}, in.source); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func policy() guanchao.FallbackPolicy {
	return guanchao.FallbackPolicy{On: []model.ErrorKind{model.ErrTimeout, model.ErrTransport}, Required: contract(),
		Candidates: []guanchao.FallbackCandidate{{Selection: standby.selection(), Authorized: true}}}
}

func run() error {
	ctx := context.Background()
	at := time.Unix(0, 0)
	timeout := providertest.Reply{Err: &net.DNSError{IsTimeout: true}}
	backup := providertest.Reply{Status: 200, Body: `{"delay":"4m","rows":[{"date":"2024-04-01","close":"1230","unit":"cent"},{"date":"2024-04-02","close":"1250","unit":"cent"}]}`}
	check := providertest.Reply{Status: 200, Body: `{"delay":"3m","rows":[{"date":"2024-04-01","close":"12.30","unit":"currency"}]}`}
	c, err := client("demo",
		input{primary, providertest.NewRecorder(at, timeout, timeout)},
		input{standby, providertest.NewRecorder(at, backup)},
		input{control, providertest.NewRecorder(at, check)})
	if err != nil {
		return err
	}
	selected, err := guanchao.QueryWithFallback(ctx, c, daily, primary.selection(), sample, policy())
	if err != nil {
		return err
	}
	other, err := guanchao.Query(ctx, c, daily, control.selection(), sample)
	if err != nil {
		return err
	}
	report, err := guanchao.Compare(
		guanchao.ComparisonInput{Contract: contract(), Result: selected.Result, Attempts: selected.Attempts},
		guanchao.ComparisonInput{Contract: contract(), Result: other})
	if err != nil {
		return err
	}
	for _, attempt := range report.Left.Attempts {
		if attempt.Err != nil {
			fmt.Println(attempt.Source, attempt.Err)
		}
	}
	meta := report.Left.Meta
	fmt.Println(meta.Source, meta.Coverage.Dates.Start, meta.Coverage.Dates.End)
	for _, diff := range report.Differences {
		if diff.Right == nil {
			fmt.Println(diff.Left.Raw.Date, "missing", report.Right.Meta.Source)
		} else if diff.UnitMismatch && diff.Left != nil && diff.Left.Normalized != nil {
			fmt.Println(diff.Left.Raw.Date, diff.Left.Raw.Value.Number, diff.Left.Raw.Value.Unit, "=", diff.Left.Normalized.Number, diff.Left.Normalized.Currency)
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
