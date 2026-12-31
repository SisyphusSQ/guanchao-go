package taifex_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/taifex"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

var sel = gc.Selection{Source: taifex.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
var day = taifex.Key{Product: taifex.Gold, Month: "202702", Session: taifex.Regular}
var night = taifex.Key{Product: taifex.Brent, Month: "202703", Session: taifex.AfterHours}

const gold = `{"Date":"20261230","Contract":"GDF","ContractMonth(Week)":"202702","TradingSession":"一般","Open":"10","High":"12","Low":"9","Last":"11.0","SettlementPrice":"10.7","OpenInterest":"3","Volume":"2","Other":"extra"}`
const brent = `{"Date":"20261231","Contract":"BRF","ContractMonth(Week)":"202703","TradingSession":"盤後","Open":"-","High":"-","Low":"-","Last":"-","SettlementPrice":"-","OpenInterest":"","Volume":"0"}`

func query(t *testing.T, status int, body string, keys ...taifex.Key) (model.Result[taifex.Report], error) {
	t.Helper()
	return queryType(t, status, "application/json; charset=utf-8", body, keys...)
}
func queryType(t *testing.T, status int, media, body string, keys ...taifex.Key) (model.Result[taifex.Report], error) {
	t.Helper()
	n := 0
	cfg := taifex.Config{TermsConfirmed: true, Transport: transport(func(req *http.Request) (*http.Response, error) {
		n++
		if n != 1 || req.Method != "GET" || req.URL.String() != "https://openapi.taifex.com.tw/v1/DailyMarketReportFut" || req.Header.Get("Authorization") != "" {
			t.Fatal("意外请求")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {media}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	c, err := taifex.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return gc.Query(t.Context(), c, taifex.DailyEndpoint(), sel, taifex.Query{Keys: keys})
}

func TestDailyReportMedia(t *testing.T) {
	const binary = "application/octet-stream"
	const sample = "[" + gold + "]"
	for _, tc := range []struct {
		media, body string
		cause       error
	}{
		{binary, sample, nil}, {binary, "<html>busy</html>", model.ErrParse},
		{binary, "[\xff]", model.ErrParse}, {binary + "; charset=big5", sample, model.ErrProtocol},
		{"text/html", sample, model.ErrProtocol}, {"", sample, model.ErrProtocol},
	} {
		r, e := queryType(t, http.StatusOK, tc.media, tc.body, day)
		if !errors.Is(e, tc.cause) || tc.cause != nil && len(r.Records) != 0 || tc.cause == nil && (len(r.Records) != 1 || r.Records[0].Value.Key != day || r.Meta.Collected == nil) {
			t.Errorf("media %q: %d records, err %v", tc.media, len(r.Records), e)
		}
	}
}

func TestSingleMonthsAndSessions(t *testing.T) {
	body := "[" + brent + "," + gold + "," + strings.Replace(gold, "202702", "202702/202704", 1) + "," + strings.Replace(gold, "一般", "盤後", 1) + "]"
	r, err := query(t, 200, body, day, night)
	if err != nil || len(r.Records) != 2 || r.Meta.Collected == nil || r.Meta.Delay != nil || r.Meta.Precision != model.PrecisionDate {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Key != day || a.Day != "2026-12-30" || a.Last.Number.String() != "11.0" || a.SettlementPrice.Number.String() != "10.7" || a.Last.Currency != "USD" || a.Per != "troy_ounce" || a.Size != 1 {
		t.Fatal(a)
	}
	if b.Key != night || b.Day != "2026-12-31" || b.Zone != "Asia/Taipei" || r.Records[1].Meta.Coverage.Dates.Start != b.Day || b.Last.Number != nil || b.Last.Missing != model.MissingPlaceholder || b.SettlementPrice.Number != nil || b.Volume.Number.Sign() != 0 || b.OpenInterest.Missing != model.MissingEmpty || b.Last.Currency != "TWD" || b.Per != "barrel" || b.Size != 200 {
		t.Fatal(b)
	}
	raw, err := json.Marshal(r)
	if err != nil || json.Unmarshal(raw, &r) != nil {
		t.Fatal(err)
	}
}

func TestDayAndContractGaps(t *testing.T) {
	missing := day
	missing.Month = "202704"
	bad := strings.Replace(gold, `"Volume":"2"`, `"Volume":"2.1"`, 1)
	bad = strings.Replace(bad, `"Last":"11.0"`, `"Last":"-"`, 1)
	bad = strings.Replace(bad, `"High":"12"`, `"High":null`, 1)
	r, err := query(t, 200, "["+bad+","+brent+"]", day, missing, night)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrData) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Volume != nil || v.High != nil || v.Last.Number != nil || v.SettlementPrice.Number.String() != "10.7" || r.Records[1].Value.Key != night {
		t.Fatal(r)
	}
	dup, err := query(t, 200, "["+gold+","+brent+","+gold+"]", day, night)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, gc.ErrKeyConflict) || len(dup.Records) != 1 || dup.Records[0].Value.Key != night {
		t.Fatal(dup, err)
	}
}

func TestWireAndAccess(t *testing.T) {
	for _, tt := range []struct {
		status int
		body   string
		want   error
	}{
		{403, "denied", model.ErrUnauthorized}, {429, "wait", model.ErrRateLimited}, {200, "[]", model.ErrNotCovered},
		{200, "null", model.ErrParse}, {200, "[" + strings.Replace(gold, "20261230", "20260230", 1) + "]", model.ErrProtocol},
		{200, "[" + strings.Replace(gold, "一般", "unidentified", 1) + "]", model.ErrProtocol},
		{200, "[" + strings.Replace(gold, `"Last":`, `"last":"0","Last":`, 1) + "]", model.ErrParse},
	} {
		got, err := query(t, tt.status, tt.body, day)
		if !errors.Is(err, tt.want) || got.Empty() || len(got.Records) > 0 {
			t.Fatal(got, err)
		}
	}
}

func TestPermissionsBeforeTransport(t *testing.T) {
	cfg := taifex.Config{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("越权请求"); return nil, nil })}
	if _, err := taifex.NewClient(cfg); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	cfg.TermsConfirmed = true
	c, err := taifex.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ep := taifex.DailyEndpoint()
	for _, keys := range [][]taifex.Key{nil, {day, day}, {{Product: taifex.Gold, Month: "202713", Session: taifex.Regular}}, {{Product: "GC", Month: "202702", Session: taifex.AfterHours}}} {
		if _, err := gc.Query(t.Context(), c, ep, sel, taifex.Query{Keys: keys}); err == nil {
			t.Fatal(keys)
		}
	}
	q := taifex.Query{Keys: []taifex.Key{day}}
	noUse := sel
	noUse.Use = ""
	if _, err = gc.Query(t.Context(), c, ep, noUse, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	offline, err := taifex.NewClient(cfg, gc.WithEnvironment(gc.Offline))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = gc.Query(t.Context(), offline, ep, sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestOtherSessionSurvivesInvalidRow(t *testing.T) {
	for _, bad := range []string{strings.Replace(gold, "20261230", "20261399", 1), strings.Replace(gold, "一般", "unknown", 1)} {
		r, err := query(t, 200, "["+bad+","+brent+"]", day, night)
		if !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Key != night {
			t.Fatal("坏行不应清除另一份可核的场次", r, err)
		}
	}
}

func TestIsolateBrokenRow(t *testing.T) {
	for _, bad := range []string{"1", strings.Replace(gold, `"Last":`, `"last":"0","Last":`, 1)} {
		r, err := query(t, 200, "["+bad+","+brent+"]", day, night)
		if !errors.Is(err, model.ErrParse) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Key != night {
			t.Fatal(r, err)
		}
	}
	r, err := query(t, 200, "["+gold+",", day)
	if !errors.Is(err, model.ErrParse) || len(r.Records) != 0 {
		t.Fatal("整包截断不可交付", r, err)
	}
}

func TestAfterHoursSettlementPlaceholder(t *testing.T) {
	after := strings.Replace(brent, `"SettlementPrice":"-"`, `"SettlementPrice":"NULL"`, 1)
	r, err := query(t, 200, "["+after+"]", night)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	if v := r.Records[0].Value.SettlementPrice; v == nil || v.Number != nil || v.Missing != model.MissingPlaceholder || v.Currency != "TWD" {
		t.Fatal(v)
	}

	// 只有盘后结算列见过该字串。JSON null、其他字段和一般时段不得宽免。
	regular := strings.Replace(gold, `"SettlementPrice":"10.7"`, `"SettlementPrice":"NULL"`, 1)
	damaged := strings.Replace(after, `"NULL"`, `null`, 1)
	damaged = strings.Replace(damaged, `"Open":"-"`, `"Open":"NULL"`, 1)
	r, err = query(t, 200, "["+regular+","+damaged+"]", day, night)
	if !errors.Is(err, model.ErrParse) || !errors.Is(err, model.ErrProtocol) || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	if r.Records[0].Value.SettlementPrice != nil || r.Records[1].Value.SettlementPrice != nil || r.Records[1].Value.Open != nil {
		t.Fatal(r.Records)
	}
}
