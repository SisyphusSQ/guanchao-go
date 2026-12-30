package ashareapi_test

import (
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	g "github.com/SisyphusSQ/guanchao-go"
	a "github.com/SisyphusSQ/guanchao-go/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/etf"
	"github.com/SisyphusSQ/guanchao-go/index"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/providertest"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

const wrongPrice = `"data":[{"date":"2024-07-22","code":"other","last":"1.20"}]}`

func TestRejectedQuoteBatch(t *testing.T) {
	sh := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetStock, Code: "600000"}
	ids := []model.InstrumentID{sh, sz}
	for _, tc := range []struct {
		name   string
		status int
		fields string
		stop   model.ErrorKind
	}{
		{"rate", 200, `"reason":"rate_limited",`, model.ErrRateLimited},
		{"upstream", 200, `"reason":"upstream_rate_limited",`, model.ErrRateLimited},
		{"wait", 200, `"retry_after_s":120,`, model.ErrRateLimited},
		{"denied", 403, "", model.ErrUnauthorized},
		{"timeout", 200, `"reason":"timeout",`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(25 * 365 * 24 * time.Hour)
				first := providertest.Reply{Status: tc.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: priceHead + `"degraded":true,` + tc.fields + wrongPrice}
				tr := providertest.NewRecorder(time.Time{}, first, providertest.Reply{Status: 200, Header: first.Header, Body: sample})
				c, err := a.NewClient(a.Config{Transport: tr, Products: []a.Product{a.MainlandQuote}, ConfirmedCNY: ids})
				if err != nil {
					t.Fatal(err)
				}
				b, err := stock.QueryReportedBatch(t.Context(), c, selectQuote, ids)
				if len(b.Items) != 2 || b.Items[0].Quote != nil || tc.status == 200 && !errors.Is(b.Items[0].Err, model.ErrProtocol) {
					t.Fatal("错券响应被采纳或协议错误丢失", err)
				}
				if tc.stop != "" {
					if !errors.Is(err, tc.stop) || !errors.Is(b.Items[0].Err, tc.stop) || !b.Items[1].Skipped || len(tr.Calls()) != 1 {
						t.Fatal("拒绝首券后丢失停止信号", err, len(tr.Calls()))
					}
				} else if errors.Is(err, model.ErrRateLimited) || b.Items[1].Quote == nil || len(tr.Calls()) != 2 {
					t.Fatal("普通降级不能推断为限流", err)
				}
			})
		})
	}
}

func freePriceError(t *testing.T, product a.Product, body string) error {
	t.Helper()
	tr := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: body})
	c, err := a.NewClient(a.Config{Transport: tr, Products: []a.Product{product}})
	if err != nil {
		t.Fatal(err)
	}
	switch product {
	case a.ETFQuote:
		_, err = g.Query(t.Context(), c, etf.ReportedQuoteEndpoint(), selectQuote, shETF)
	case a.SectorQuote:
		_, err = g.Query(t.Context(), c, a.SectorQuoteEndpoint(), selectQuote, boardCode)
	case a.SectorDaily:
		_, err = g.Query(t.Context(), c, a.SectorDailyEndpoint(), selectQuote, a.SectorDays{Code: boardCode, Days: []model.Date{"2024-07-22"}})
	case a.OverseasQuote:
		_, err = g.Query(t.Context(), c, a.OverseasEndpoint(), selectQuote, a.Apple)
	case a.IndexRollingDays:
		q := index.QuoteRequest{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetIndex, Code: "000300"}, Publisher: "沪深两所"}
		_, err = g.Query(t.Context(), c, index.RollingDaysEndpoint(), selectQuote, q)
	case a.CommodityBar:
		_, err = g.Query(t.Context(), c, a.CommodityEndpoint(), selectQuote, a.WTICrude)
	default:
		t.Fatal(product)
	}
	return err
}

func TestRejectedPriceLimit(t *testing.T) {
	for _, product := range []a.Product{a.ETFQuote, a.SectorQuote, a.OverseasQuote, a.SectorDaily, a.IndexRollingDays, a.CommodityBar} {
		t.Run(string(product), func(t *testing.T) {
			head := priceHead
			if product == a.SectorDaily || product == a.IndexRollingDays || product == a.CommodityBar {
				head = commodityHead
			}
			err := freePriceError(t, product, head+`"degraded":true,"reason":"upstream_rate_limited",`+wrongPrice)
			if !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrRateLimited) {
				t.Fatal(model.ErrorKinds(err))
			}
		})
	}
}
