package quantsonar_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestHolderTradeReports(t *testing.T) {
	q := qs.HolderTradeQuery{ID: requested.ID, Dates: model.DateRange{Start: "2025-01-01", End: "2025-01-31"}}
	c := metricClient(t, qs.HolderTrades, "/v1/market/holder-trade", "start_date", "20250101", `[
 {"symbol":"600000.SH","ann_date":"20250120","holder_name":"甲","holder_type":"G","in_de":"DE","begin_date":"20241210","close_date":"20250115","change_vol":12,"after_share":0,"change_ratio":0.045,"avg_price":null},
 {"symbol":"600000.SH","ann_date":"20250120","holder_name":"乙","in_de":"IN","change_vol":9},
 {"symbol":"600000.SH","ann_date":"20250120","holder_name":"丙","in_de":"other","change_vol":2},
 {"symbol":"600000.SH","ann_date":"20250120","holder_name":"丁","in_de":"IN","begin_date":"20250117","close_date":"20250101"},
 {"symbol":"600000.SH","ann_date":"20250201","holder_name":"戊","in_de":"IN"},
 {"symbol":"000001.SZ","ann_date":"20250121","holder_name":"己","in_de":"DE"}
 ]`)
	r, err := gc.Query(t.Context(), c, qs.HolderTradeEndpoint(), selection, q)
	if !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || len(r.Failures) != 4 {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.After.Sign() != 0 || a.Changed.String() != "12" || a.Direction != "DE" || a.Role != "G" || a.AveragePrice != nil || a.ChangePercent.String() != "0.045" || a.Begin != "2024-12-10" || b.After != nil || b.Direction != "IN" {
		t.Fatal(a, b)
	}
}
