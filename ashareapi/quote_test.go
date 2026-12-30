package ashareapi_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/providertest"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

var sz = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000002"}
var selectQuote = guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

const sample = `{"ok":true,"endpoint":"quote","tier":"free","source":"multi","data":[{"date":"2024-07-22","open":"10","low":"9.11","high":"11","last":"10.20","volume":"12.25","amount":"12495","turnover":"0.15"},{"date":"2024-07-19","last":"10.10"}]}`

func setup(t *testing.T, status int, body string) (*guanchao.Client, *providertest.Recorder) {
	t.Helper()
	r := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: body})
	c, err := ashareapi.NewClient(ashareapi.Config{Transport: r, Products: []ashareapi.Product{ashareapi.MainlandQuote}, ConfirmedCNY: []model.InstrumentID{sz}}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, r
}

func TestDateOnlyQuote(t *testing.T) {
	c, rec := setup(t, 200, sample)
	q := stock.ReportedQuoteEndpoint()
	bad := sz
	bad.Code = "000003"
	if _, err := guanchao.Query(t.Context(), c, q, selectQuote, bad); !errors.Is(err, model.ErrUnsupported) || len(rec.Calls()) != 0 {
		t.Fatal(err)
	}
	got, err := guanchao.Query(t.Context(), c, q, selectQuote, sz)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrTimeUncertain) || len(got.Records) != 1 || len(rec.Calls()) != 1 {
		t.Fatal(got, err)
	}
	v := got.Records[0].Value
	at := time.Date(2024, 7, 22, 2, 0, 0, 0, time.UTC)
	if v.At != nil || v.Fields.PreviousClose != nil || v.Symbol != "sz000002" || v.Echoed || v.Date != "2024-07-22" || v.Upstream != "multi" || v.Delivery != stock.Delayed ||
		v.RefreshInterval != 5*time.Minute || got.Meta.Delay != nil || got.Meta.Collected == nil || *got.Meta.Collected != v.Received ||
		v.FreshnessAt(at, time.Hour) != stock.FreshnessUnknown || v.FreshnessAt(at.AddDate(0, 0, 1), time.Hour) != stock.Stale {
		t.Fatal("日期、刷新间隔或上一行价格被冒充为实时报价事实")
	}
	if _, err := v.AgeAt(at); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	volume, e := v.Fields.Volume.Convert(model.UnitShare, v.Lot)
	rate, er := v.Fields.Turnover.Convert(model.UnitRatio, nil)
	if e != nil || er != nil || volume.Normalized.Number.Cmp(model.DecimalFromInt(1225)) != 0 || rate.Normalized.Number.String() != "0.0015" {
		t.Fatal(e, er)
	}
}

func TestQuoteCacheAndErrors(t *testing.T) {
	degraded := strings.Replace(sample, `"data":`, `"stale":true,"stale_age_s":15,"retry_after_s":90,"degraded":true,"reason":"rate_limited","data":`, 1)
	c, rec := setup(t, 200, degraded)
	q := stock.ReportedQuoteEndpoint()
	r, err := guanchao.Query(t.Context(), c, q, selectQuote, sz)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if !v.Degraded || v.Reason != "rate_limited" || v.RetryAfter == nil || *v.RetryAfter != 90*time.Second || !v.ServiceStale || v.ServiceAge == nil || *v.ServiceAge != 15*time.Second || v.FreshnessAt(time.Date(2024, 7, 22, 2, 0, 0, 0, time.UTC), time.Hour) != stock.Stale {
		t.Fatal("未保留上游降级和缓存年龄")
	}
	if _, err := guanchao.Query(t.Context(), c, q, selectQuote, sz); !errors.Is(err, model.ErrRateLimited) || len(rec.Calls()) != 1 {
		t.Fatal("忽略建议等待", err)
	}
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{200, `{"ok":false,"data":[]}`, model.ErrNotCovered},
		{200, strings.Replace(sample, "2024-07-19", "2024-07-22", 1), stock.ErrDuplicateQuote},
		{200, strings.Replace(sample, `"last":"10.20"`, `"last":"1","last":"2"`, 1), model.ErrProtocol},
		{200, strings.Replace(sample, `"last":"10.20"`, `"code":"sh600003"`, 1), model.ErrProtocol},
		{403, "", model.ErrUnauthorized}, {429, "", model.ErrRateLimited},
	} {
		c, rec := setup(t, tc.status, tc.body)
		out, err := guanchao.Query(t.Context(), c, q, selectQuote, sz)
		if !errors.Is(err, tc.want) || len(out.Records) != 0 || out.Empty() || len(rec.Calls()) != 1 {
			t.Fatal(tc.want, out, err)
		}
	}
}

// 没有可用行时，服务给出的等待窗口仍对后续端点有效。
func TestEmptyResponseCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for i, body := range []string{
			`{"ok":false,"reason":"rate_limited","retry_after_s":90,"data":[]}`,
			`{"ok":true,"endpoint":"quote","tier":"free","source":"multi","retry_after_s":90,"data":[]}`,
		} {
			c, rec := setup(t, 200, body)
			ep := stock.ReportedQuoteEndpoint()
			_, err := guanchao.Query(t.Context(), c, ep, selectQuote, sz)
			if !errors.Is(err, []error{model.ErrRateLimited, model.ErrNotCovered}[i]) {
				t.Fatal(err)
			}
			time.Sleep(36 * time.Second)
			_, err = guanchao.Query(t.Context(), c, ep, selectQuote, sz)
			if !errors.Is(err, model.ErrRateLimited) || len(rec.Calls()) != 1 {
				t.Error("建议等待窗口失效", err)
			}
		}
	})
}
