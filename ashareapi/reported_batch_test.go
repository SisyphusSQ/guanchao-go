package ashareapi_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/providertest"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

func TestSerialBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(25 * 365 * 24 * time.Hour)
		bj := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Code: "920000", Asset: model.AssetStock}
		sh := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Code: "600000", Asset: model.AssetStock}
		for _, limited := range []bool{false, true} {
			body := sample
			if limited {
				body = strings.Replace(sample, `"data":`, `"degraded":true,"reason":"rate_limited","data":`, 1)
			}
			rep := providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: body}
			tr := providertest.NewRecorder(time.Time{}, rep, rep)
			c, err := ashareapi.NewClient(ashareapi.Config{Transport: tr, Products: []ashareapi.Product{ashareapi.MainlandQuote}, ConfirmedCNY: []model.InstrumentID{sh, sz}}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
			if err != nil {
				t.Fatal(err)
			}
			got, err := stock.QueryReportedBatch(t.Context(), c, selectQuote, []model.InstrumentID{sh, bj, sz, sh})
			if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrTimeUncertain) || got.Items[0].Quote == nil || got.Items[0].Meta == nil || got.Items[0].Meta.Precision != model.PrecisionDate || len(got.Items) != 3 {
				t.Fatal(err, got.Completeness)
			}
			if limited {
				if !errors.Is(err, model.ErrRateLimited) || len(tr.Calls()) != 1 || !got.Items[1].Skipped || !got.Items[2].Skipped {
					t.Fatal("限流后仍继续分派", err)
				}
			} else if len(tr.Calls()) != 2 || got.Items[1].Status != stock.QuoteUncovered || got.Items[2].Quote == nil || got.Items[2].Quote.ID != sz {
				t.Fatal("匿名请求范围或逐券状态不符", err)
			}
		}
	})
}
