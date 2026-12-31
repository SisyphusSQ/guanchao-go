package ashareapi_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	g "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const wrongPrice = `"data":[{"date":"2024-07-22","code":"other","last":"1.20"}]}`

func TestReportedQuoteAvailability(t *testing.T) {
	for _, tc := range []struct {
		fields  string
		limited bool
	}{
		{`"reason":"rate_limited",`, true},
		{`"reason":"upstream_rate_limited",`, true},
		{`"retry_after_s":30,`, true},
		{`"reason":"timeout",`, false},
	} {
		c, _ := setup(t, 200, priceHead+`"degraded":true,`+tc.fields+`"data":[`+boardRow+"]}")
		r, err := g.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selectQuote, sz)
		if len(r.Records) != 1 || !r.Records[0].Value.Degraded || errors.Is(err, model.ErrRateLimited) != tc.limited {
			t.Fatalf("未保留原报和对应限制 %s %v", tc.fields, err)
		}
		found := false
		for _, f := range r.Failures {
			if errors.Is(f.Err, model.ErrRateLimited) && f.Instrument != nil && *f.Instrument == sz && f.Coverage.Dates != nil && f.Coverage.Dates.Contains(r.Records[0].Value.Date) {
				found = true
			}
		}
		if found != tc.limited {
			t.Errorf("未按证券和原报日期说明可用性 %s", tc.fields)
		}
	}
}

func TestMissingStatusCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, tr := setup(t, 200, `{"endpoint":"quote","retry_after_s":100,"data":[]}`)
		q := stock.ReportedQuoteEndpoint()
		_, err := g.Query(t.Context(), c, q, selectQuote, sz)
		if !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrRateLimited) {
			t.Error(model.ErrorKinds(err))
		}
		time.Sleep(40 * time.Second)
		if _, err = g.Query(t.Context(), c, q, selectQuote, sz); !errors.Is(err, model.ErrRateLimited) || len(tr.Calls()) != 1 {
			t.Fatal("未遵守明确等待", err)
		}
	})
}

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

func anonymousQueryError(t *testing.T, product a.Product, body string) error {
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
	case a.MarketBreadth:
		_, err = g.Query(t.Context(), c, a.BreadthEndpoint(), selectQuote, a.BreadthQuery{})
	case a.TradeCalendar:
		_, err = g.Query(t.Context(), c, a.TradeCalendarEndpoint(), selectQuote, model.DateRange{Start: "2024-07-22", End: "2024-07-22"})
	default:
		t.Fatal(product)
	}
	return err
}

func TestRejectedStructuredLimit(t *testing.T) {
	for product, endpoint := range map[a.Product]string{a.MarketBreadth: "changedist", a.TradeCalendar: "trade-calendar"} {
		t.Run(string(product), func(t *testing.T) {
			for _, fields := range []string{`"source":"wrong label"`, `"source":"multi","stale_age_s":-1`} {
				body := `{"ok":true,"endpoint":"` + endpoint + `","tier":"free","reason":"rate_limited","structured":[{}],` + fields + `}`
				err := anonymousQueryError(t, product, body)
				if !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrRateLimited) {
					t.Error(model.ErrorKinds(err))
				}
			}
		})
	}
}

func TestEmptyDeliveryCooldown(t *testing.T) {
	// HTTP 200 没有 Retry-After 头，等待仅在失败响应的业务字段中。
	err := anonymousQueryError(t, a.IndexRollingDays, `{"ok":false,"tier":"free","degraded":true,"reason":"private","retry_after_s":60,"data":[]}`)
	if !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrRateLimited) || a.RetryAfter(err) != time.Minute || strings.Contains(err.Error(), "private") {
		t.Fatal(model.ErrorKinds(err), a.RetryAfter(err))
	}
	for product, body := range map[a.Product]string{
		a.IndexRollingDays: commodityHead + `"retry_after_s":90,"data":[{"date":"2024-07-22"}]}`,
		a.SectorDaily:      commodityHead + `"reason":"rate_limited","retry_after_s":90,"data":[{"date":"2024-07-22"}]}`,
		a.OverseasQuote:    priceHead + `"retry_after_s":90,"data":[{"date":"2024-07-22"}]}`,
		a.CommodityBar:     commodityHead + `"retry_after_s":90,"data":[{"date":"2024-07-22"}]}`,
		a.MarketBreadth:    `{"ok":true,"tier":"free","source":"multi","endpoint":"changedist","retry_after_s":90,"structured":[{}]}`,
		a.TradeCalendar:    `{"ok":true,"tier":"free","source":"multi","endpoint":"trade-calendar","retry_after_s":90,"structured":[{}]}`,
	} {
		t.Run(string(product), func(t *testing.T) {
			if err := anonymousQueryError(t, product, body); !errors.Is(err, model.ErrRateLimited) || a.RetryAfter(err) != 90*time.Second {
				t.Fatal(model.ErrorKinds(err), a.RetryAfter(err))
			}
		})
	}
}

func TestRejectedPriceLimit(t *testing.T) {
	for _, product := range []a.Product{a.ETFQuote, a.SectorQuote, a.OverseasQuote, a.SectorDaily, a.IndexRollingDays, a.CommodityBar} {
		t.Run(string(product), func(t *testing.T) {
			head := priceHead
			if product == a.SectorDaily || product == a.IndexRollingDays || product == a.CommodityBar {
				head = commodityHead
			}
			err := anonymousQueryError(t, product, head+`"degraded":true,"reason":"upstream_rate_limited",`+wrongPrice)
			if !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrRateLimited) || a.RetryAfter(err) != 0 {
				t.Fatal(model.ErrorKinds(err))
			}
		})
	}
}

func TestEmptyCappedPrices(t *testing.T) {
	for _, product := range []a.Product{a.SectorDaily, a.IndexRollingDays, a.CommodityBar} {
		t.Run(string(product), func(t *testing.T) {
			for _, tc := range []struct {
				fields       string
				capped, wait bool
			}{
				{`"range_capped":false,`, false, false},
				{`"range_capped":{"available_from":"2024-07-23"},`, true, false},
				{`"range_capped":true,"retry_after_s":90,`, true, true},
			} {
				err := anonymousQueryError(t, product, commodityHead+tc.fields+`"data":[]}`)
				if !errors.Is(err, model.ErrNotCovered) || errors.Is(err, g.ErrTruncated) != tc.capped || errors.Is(err, model.ErrRateLimited) != tc.wait {
					t.Errorf("空页 capped=%v wait=%v, got %v", tc.capped, tc.wait, err)
				}
			}
		})
	}
}

func TestAnonymousRowBudget(t *testing.T) {
	var rows []string
	for i := range 31 {
		d, _ := model.Date("2024-07-22").AddDays(-i)
		rows = append(rows, `{"date":"`+string(d)+`","last":"1.20"}`)
	}
	for _, first := range []int{30, 31} {
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(25 * 365 * 24 * time.Hour)
			// 空响应和未知失败各保留 30 行，20 行的部分原报按实收计。
			// 前 66 次共计 1970 或 1971 行，仅前者够预留下一页。
			replies := make([]providertest.Reply, 67)
			for i := range replies {
				n := 30
				switch i {
				case 0:
					n = first
				case 1:
					n = 0
				case 3:
					n = 20
				}
				body := priceHead + `"data":[` + strings.Join(rows[:n], ",") + "]}"
				if i == 2 {
					body = `{"ok":false}`
				}
				replies[i] = providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: body}
			}
			tr := providertest.NewRecorder(time.Time{}, replies...)
			c, err := a.NewClient(a.Config{Transport: tr, Products: []a.Product{a.ETFQuote}})
			if err != nil {
				t.Fatal(err)
			}
			for i := range replies {
				_, err = g.Query(t.Context(), c, etf.ReportedQuoteEndpoint(), selectQuote, shETF)
				if i == 0 && first == 31 {
					if !errors.Is(err, model.ErrProtocol) {
						t.Fatal("越限响应被采纳", err)
					}
				} else if i == 1 || i == 2 {
					if !errors.Is(err, model.ErrNotCovered) {
						t.Fatal("缺报未识别", err)
					}
				} else if i == 66 && first == 31 {
					if !errors.Is(err, model.ErrQuota) || len(tr.Calls()) != 66 {
						t.Fatal("超额请求未被拦截", err, len(tr.Calls()))
					}
				} else if !errors.Is(err, model.ErrPartial) {
					t.Fatal("有效部分原报被拒绝", i, err)
				}
			}
		})
	}
}
