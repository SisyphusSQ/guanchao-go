package tickflow_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func TestReportedMarketPermissions(t *testing.T) {
	ids := quoteIDs()
	replies := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: 403})
	cfg := tickflow.MarketQuoteConfig{QuoteConfig: tickflow.QuoteConfig{Transport: replies, ConfirmedCNY: ids, Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: "fixture"}, nil)}, MinInterval: 60 * time.Second}
	if _, err := tickflow.NewMarketQuoteClient(cfg); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	single := quoteClient(t, ids, replies)
	ep := stock.ReportedMarketEndpoint()
	if _, err := guanchao.Query(t.Context(), single, ep, selected, ids); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	cfg.ConfirmedPool = true
	client, err := tickflow.NewMarketQuoteClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(t.Context(), client, stock.ReportedQuoteEndpoint(), selected, ids[0]); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := stock.QueryReportedBatch(t.Context(), client, selected, ids); !errors.Is(err, model.ErrUnsupported) || len(replies.Calls()) > 0 {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(t.Context(), client, ep, selected, ids); !errors.Is(err, model.ErrUnauthorized) || len(replies.Calls()) != 1 {
		t.Fatal(err)
	}
}

func TestReportedMarketPool(t *testing.T) {
	ids := quoteIDs()
	rows := []string{"000005.SZ", "600008.SH", "920000.BJ", "000008.SZ", "000006.SZ", "000007.SZ"}
	for i, sym := range rows {
		rows[i] = quoteRow(sym)
	}
	replies := providertest.NewRecorder(time.Time{}, reply(`{"data":[`+strings.Join(rows, ",")+`]}`))
	tr := transport(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.String() != "https://api.tickflow.org/v1/quotes?universes=CN_Equity_A" || req.Header.Get("X-Api-Key") != "fixture" {
			t.Fatal("整池请求权限或范围不符")
		}
		return replies.RoundTrip(req)
	})
	cfg := tickflow.MarketQuoteConfig{QuoteConfig: tickflow.QuoteConfig{Transport: tr, ConfirmedCNY: ids, Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: "fixture"}, nil), VolumeUnit: model.UnitShare, AmountUnit: model.UnitCurrency}, ConfirmedPool: true, MinInterval: time.Minute}
	client, err := tickflow.NewMarketQuoteClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	result, err := guanchao.Query(t.Context(), client, stock.ReportedMarketEndpoint(), selected, ids)
	if err != nil || len(result.Records) != 6 || len(replies.Calls()) != 1 || result.Meta.Collected == nil || result.Records[2].Value.ID != ids[2] || result.Records[2].Meta == nil {
		t.Fatal(err, result.Completeness)
	}
}
