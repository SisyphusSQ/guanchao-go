package tickflow_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func quoteRow(symbol string) string {
	row := strings.TrimSuffix(strings.TrimPrefix(quoteBody, `{"data":[`), `]}`)
	return strings.Replace(row, "000008.SZ", symbol, 1)
}

func quoteIDs() []model.InstrumentID {
	ids := []model.InstrumentID{sz, sh, {Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920000"}}
	for _, code := range []string{"000007", "000006", "000005"} {
		id := sz
		id.Code = code
		ids = append(ids, id)
	}
	return ids
}

func quoteClient(t *testing.T, ids []model.InstrumentID, tr http.RoundTripper) *guanchao.Client {
	t.Helper()
	cfg := tickflow.QuoteConfig{ConfirmedCNY: ids, Transport: tr, Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: "fixture"}, nil), VolumeUnit: model.UnitShare, AmountUnit: model.UnitCurrency}
	c, err := tickflow.NewQuoteClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReportedBatchSplitAndMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(25 * 365 * 24 * time.Hour) // 超过合成行情时刻，并使用虚拟时钟等待第二批。
		ids := quoteIDs()
		var sent []string
		tr := transport(func(req *http.Request) (*http.Response, error) {
			symbols := req.URL.Query().Get("symbols")
			sent = append(sent, symbols)
			if req.Header.Get("X-Api-Key") != "fixture" || req.URL.Path != "/v1/quotes" || len(req.URL.Query()) != 1 {
				t.Fatal("账号接口或权限头错误")
			}
			var rows []string
			for _, symbol := range slices.Backward(strings.Split(symbols, ",")) {
				rows = append(rows, quoteRow(symbol))
			}
			return providertest.NewRecorder(time.Time{}, reply(`{"data":[`+strings.Join(rows, ",")+`]}`)).RoundTrip(req)
		})
		c := quoteClient(t, ids, tr)
		got, err := stock.QueryReportedBatch(t.Context(), c, selected, append(ids, sh))
		if err != nil || got.Completeness != model.Complete || len(got.Items) != 6 || !slices.Equal(sent, []string{"000008.SZ,600008.SH,920000.BJ,000007.SZ,000006.SZ", "000005.SZ"}) || !slices.Equal(got.Items[1].Positions, []int{1, 6}) {
			t.Fatal(err, sent, got.Completeness)
		}
		for i, v := range got.Items {
			if v.ID != ids[i] || v.Status != stock.QuoteReported || v.Quote == nil || v.Quote.ID != v.ID || v.Err != nil {
				t.Fatal(i, v.Status, v.Err)
			}
		}
		if len(got.Chunks) != 2 || got.Chunks[1].First != 5 || got.Chunks[1].Rows != 1 || got.Chunks[0].Total != nil {
			t.Fatal(got.Chunks)
		}
	})
}

func TestReportedBatchPerSymbolGaps(t *testing.T) {
	ids := quoteIDs()[:5]
	row := quoteRow("000008.SZ")
	bj := quoteRow("920000.BJ")
	rows := []string{row, row, bj, strings.Replace(bj, "10.25", "10.26", 1), strings.Replace(quoteRow("600008.SH"), `"volume":0`, `"volume":0.5`, 1), quoteRow("000004.SZ")}
	recorder := providertest.NewRecorder(time.Time{}, reply(`{"data":[`+strings.Join(rows, ",")+`]}`))
	c := quoteClient(t, ids[:4], transport(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.RawQuery, "000006") {
			t.Fatal("不应发送未核实标的")
		}
		return recorder.RoundTrip(req)
	}))
	r, err := stock.QueryReportedBatch(t.Context(), c, selected, ids)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, stock.ErrDuplicateQuote) || !errors.Is(err, guanchao.ErrKeyConflict) || !errors.Is(err, model.ErrUnsupported) || !errors.Is(err, stock.ErrMissingQuote) || len(r.Items) != 5 || len(r.Chunks[0].Failures) != 1 {
		t.Fatal(err, r.Completeness)
	}
	if r.Items[0].Quote == nil || len(r.Items[0].Repeats) != 1 || r.Items[2].Quote != nil || len(r.Items[2].Conflicts) != 2 || !errors.Is(r.Items[1].Err, model.ErrProtocol) {
		t.Fatal("冲突、重复、坏行定位错误")
	}
	for i, status := range []stock.QuoteStatus{stock.QuoteReported, stock.QuoteFailed, stock.QuoteConflict, stock.QuoteMissing, stock.QuoteUncovered} {
		if r.Items[i].Status != status || r.Items[i].Err == nil {
			t.Fatal(i, r.Items[i].Status)
		}
	}
}

func TestReportedBatchTerminalAndUnconfirmed(t *testing.T) {
	ids := quoteIDs()
	for _, tc := range []struct {
		code int
		want error
	}{{403, model.ErrUnauthorized}, {429, model.ErrRateLimited}} {
		r := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: tc.code})
		c := quoteClient(t, ids, r)
		batch, err := stock.QueryReportedBatch(t.Context(), c, selected, ids)
		if !errors.Is(err, tc.want) || len(r.Calls()) != 1 || len(batch.Chunks) != 2 || !batch.Chunks[1].Skipped || batch.Items[4].Skipped || !batch.Items[5].Skipped || !errors.Is(batch.Items[5].Err, tc.want) {
			t.Fatal(tc.code, err, len(r.Calls()))
		}
	}
	r := providertest.NewRecorder(time.Time{})
	c := quoteClient(t, []model.InstrumentID{sh}, r)
	if _, err := guanchao.Query(t.Context(), c, stock.ReportedBatchEndpoint(), selected, ids); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	batch, err := stock.QueryReportedBatch(t.Context(), c, selected, ids[2:])
	if !errors.Is(err, model.ErrUnsupported) || len(r.Calls()) != 0 || batch.Completeness != model.NotCovered {
		t.Fatal(err, len(r.Calls()), batch.Completeness)
	}
}
