package ashareapi_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var shETF = etf.QuoteRequest{ID: model.InstrumentID{Market: "CN", Asset: model.AssetETF, Venue: "XSHG", Code: "510300"}, Currency: model.CurrencyCNY}

func TestETFAnonymous(t *testing.T) {
	calls := 0
	c, err := a.NewClient(a.Config{Products: []a.Product{a.ETFQuote}, Transport: dayTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != "https://api.ashareapi.com/v1/quote?code=sh510300" || r.Header.Get("Authorization") != "" || calls > 1 {
			t.Fatal("匿名快照范围错误")
		}
		body := strings.Replace(sample, `"data":`, `"reason":"rate_limited","retry_after_s":88,"stale":true,"data":`, 1)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gc.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selectQuote, sz); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	for _, valid := range []bool{false, true} {
		q := shETF
		if !valid {
			q.ID.Asset = model.AssetFund
		}
		r, err := gc.Query(t.Context(), c, etf.ReportedQuoteEndpoint(), selectQuote, q)
		if !valid {
			if err == nil || calls > 0 {
				t.Fatal("错误资产已请求")
			}
			continue
		}
		for _, want := range []error{model.ErrPartial, model.ErrRateLimited, model.ErrTimeUncertain, stock.ErrMissingQuote} {
			if !errors.Is(err, want) {
				t.Fatal(r, err)
			}
		}
		if len(r.Records) != 1 || calls != 1 || errors.Is(err, model.ErrUnitMismatch) {
			t.Fatal(r, err)
		}
		v := r.Records[0].Value
		if v.Date != "2024-07-22" || v.At != nil || v.Echoed || v.Fields.Volume.Unit != model.UnitLot || v.Fields.Amount.Currency != "CNY" || v.Fields.Last.Number.String() != "10.20" || v.Delivery != stock.Delayed || v.RefreshInterval != 5*time.Minute {
			t.Fatal(v)
		}
		converted, err := v.Fields.Volume.Convert(model.UnitFundShare, v.Lot)
		if err != nil || converted.Source.Number.String() != "12.25" || converted.Normalized.Number.String() != "1225" {
			t.Fatal(converted, err)
		}
		if _, err := gc.Query(t.Context(), c, etf.ReportedQuoteEndpoint(), selectQuote, q); !errors.Is(err, model.ErrRateLimited) || calls != 1 {
			t.Fatal(err)
		}
	}
}

func TestETFMinute(t *testing.T) {
	const raw = `{"code":"sh510300","time":"0930","price":"1.230","volume":"0","amount":"0"}`
	const path = "minute?code=sh510300&days=1"
	q := a.ETFMinuteQuery{QuoteRequest: shETF, Days: 1}
	c := fixtureAccount(t, a.ETFMinute, accountReply{path, 200, minutesHead + raw + `]}`})
	if _, err := gc.Query(t.Context(), c, a.SectorMinuteEndpoint(), selectQuote, a.SectorMinuteQuery{Code: boardCode, Days: 1}); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	bad := q
	bad.Days = 2
	if _, err := gc.Query(t.Context(), c, a.ETFMinuteEndpoint(), selectQuote, bad); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	r, err := gc.Query(t.Context(), c, a.ETFMinuteEndpoint(), selectQuote, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Price.String() != "1.230" || v.RawCumulativeVolume.Sign() != 0 || v.RawAmount.Sign() != 0 || v.ID != q.ID || v.Date != "" {
		t.Fatal(v)
	}
	if _, err := v.MinuteLabel(); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	c = fixtureAccount(t, a.ETFMinute, accountReply{path, 200, strings.Replace(minutesHead, "standard", "trial", 1) + raw + `]}`})
	if _, err := gc.Query(t.Context(), c, a.ETFMinuteEndpoint(), selectQuote, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	q.Days = 5
	dated := strings.Replace(raw, `"amount":"0"`, `"date":"2024-07-22"`, 1)
	dup := strings.Replace(dated, "0930", "0931", 1)
	wrong := strings.Replace(dated, "510300", "510310", 1)
	c = fixtureAccount(t, a.ETFMinute, accountReply{"minute?code=sh510300&days=5", 200, minutesHead + strings.Join([]string{dated, dup, dup, wrong, raw}, ",") + `]}`})
	r, err = gc.Query(t.Context(), c, a.ETFMinuteEndpoint(), selectQuote, q)
	if !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 || r.Records[0].Value.RawAmount != nil {
		t.Fatal(err, r)
	}
	ts, err := r.Records[0].Value.MinuteLabel()
	if err != nil || ts.Format(time.RFC3339) != "2024-07-22T09:30:00+08:00" {
		t.Fatal(ts, err)
	}
}

func TestETFMinuteAmount(t *testing.T) {
	const points = `{"code":"sh510300","date":"2024-07-22","time":"1500","price":"1.230","volume":"23","amount":"28.290"},
		{"code":"sh510300","date":"2024-07-22","time":"1530","price":"1.230","volume":"24","amount":"29.520"}`
	c := fixtureAccount(t, a.ETFMinute, accountReply{"minute?code=sh510300&days=1", 200, minutesHead + points + `]}`})
	q := a.ETFMinuteQuery{QuoteRequest: shETF, Days: 1}
	r, err := gc.Query(t.Context(), c, a.ETFMinuteEndpoint(), selectQuote, q)
	if !errors.Is(err, model.ErrUnitMismatch) || len(r.Records) != 2 {
		t.Fatal(err, r)
	}
	amounts := map[string]string{"1500": "28.290", "1530": "29.520"}
	for _, row := range r.Records {
		v := row.Value
		if v.RawAmount == nil || v.RawAmount.String() != amounts[v.Clock] {
			t.Fatal(v)
		}
		delete(amounts, v.Clock)
	}
}
