package tickflow_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func TestETFHistoricalClose(t *testing.T) {
	for venue, symbol := range map[model.Venue]string{"XSHG": "510050.SH", "XSHE": "159915.SZ"} {
		id := model.InstrumentID{Market: "CN", Venue: venue, Code: symbol[:6], Asset: model.AssetETF}
		fixture := strings.Replace(rows, "000008.SZ", symbol, 1)
		rec := providertest.NewRecorder(time.Time{}, reply(fixture))
		confirmed := map[model.InstrumentID]model.DateRange{id: {Start: "2024-01-02", End: "2024-01-03"}}
		c, err := tickflow.NewETFHistoryClient(tickflow.ETFHistoryConfig{Transport: rec}, confirmed, gc.WithEnvironment(gc.Server|gc.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		delete(confirmed, id)
		q := etf.CloseRequest{ID: id, Days: []model.Date{"2024-01-01"}}
		if _, err = gc.Query(t.Context(), c, etf.ReportedCloseEndpoint(), selected, q); !errors.Is(err, model.ErrNotCovered) || len(rec.Calls()) != 0 {
			t.Fatal(err)
		}
		q.Days = []model.Date{"2024-01-02", "2024-01-03"}
		r, err := gc.Query(t.Context(), c, etf.ReportedCloseEndpoint(), selected, q)
		if err != nil || len(r.Records) != 2 || len(rec.Calls()) != 1 {
			t.Fatal(r, err)
		}
		v := r.Records[0].Value
		if v.ID != id || v.Symbol != symbol || v.Day != q.Days[0] || v.Basis != stock.Unadjusted || v.Status != stock.Provisional || v.Received != *r.Meta.Collected || v.Close.Number.String() != "10.3" || v.Close.Currency != "CNY" || v.Close.Unit != model.UnitCurrency {
			t.Fatal(v)
		}
	}
}

func TestETFHistoricalCloseGaps(t *testing.T) {
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Code: "159915", Asset: model.AssetETF}
	q := etf.CloseRequest{ID: id, Days: []model.Date{"2024-01-02", "2024-01-03"}}
	coverage := model.DateRange{Start: q.Days[0], End: q.Days[1]}
	base := strings.Replace(rows, "000008.SZ", "159915.SZ", 1)
	for _, tc := range []struct {
		body string
		want error
		n    int
	}{
		{`{"data":{}}`, model.ErrNotCovered, 0},
		{strings.Replace(base, "1704211200000", "1704124800000", 1), gc.ErrKeyConflict, 0},
		{strings.Replace(base, "[10.3,10.6]", "[10.3,null]", 1), etf.MissingClose, 1},
		{strings.Replace(base, "[10.3,10.6]", "[0,10.6]", 1), etf.InvalidPrice, 1},
		{strings.Replace(base, `"high":`, `"price_unit":"cent","high":`, 1), model.ErrProtocol, 0},
	} {
		rec := providertest.NewRecorder(time.Time{}, reply(tc.body))
		c, err := tickflow.NewETFHistoryClient(tickflow.ETFHistoryConfig{Transport: rec}, map[model.InstrumentID]model.DateRange{id: coverage})
		if err != nil {
			t.Fatal(err)
		}
		r, err := gc.Query(t.Context(), c, etf.ReportedCloseEndpoint(), selected, q)
		if !errors.Is(err, tc.want) || len(r.Records) != tc.n || len(rec.Calls()) != 1 {
			t.Fatal(tc.want, r, err)
		}
	}
}
