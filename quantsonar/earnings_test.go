package quantsonar_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestForecastBeforePeriodAndCorrection(t *testing.T) {
	const raw = `{"symbol":"600000.SH","end_date":"20251231","ann_date":"20251025","type":"预增","net_profit_min":3,"net_profit_max":null,"last_parent_net":-0.5,"p_change_max":23.6}`
	const revised = `{"symbol":"600000.SH","end_date":"20251231","ann_date":"20260129","first_ann_date":"20251025","type":"首亏","net_profit_min":-10,"net_profit_max":-1,"p_change_min":-150.7}`
	c := companyClient(t, qs.Forecasts, "/v1/financials/forecast", "["+raw+","+revised+","+strings.Replace(revised, "-10", "1", 1)+","+strings.Replace(revised, "600000.SH", "000001.SZ", 1)+"]")
	q := qs.BusinessQuery{ID: requested.ID, PeriodEnd: "2025-12-31"}
	r, err := gc.Query(t.Context(), c, qs.ForecastEndpoint(), selection, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || len(r.Failures) != 2 {
		t.Fatal(r, err)
	}
	g := r.Records[0].Value
	if g.Announced != "2025-10-25" || g.ProfitLower.Unit != model.UnitTenThousand || g.PriorParent.Number.String() != "-0.5" || g.ProfitUpper.Missing == "" || g.ChangeUpper.Unit != model.UnitPercent {
		t.Fatal(g)
	}
	g = r.Records[1].Value
	if g.ProfitLower.Number.String() != "-10" || g.Announced != "2026-01-29" || g.FirstAnnounced != "2025-10-25" || g.Type != "首亏" {
		t.Fatal(g)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}
func TestExpressDoesNotUseForecastUnit(t *testing.T) {
	const raw = `{"symbol":"600000.SH","end_date":"20251231","ann_date":"20260227","n_income":-10.50,"total_assets":1.25e8,"diluted_roe":-1.1,"bps":0,"update_flag":1}`
	c := companyClient(t, qs.ExpressReports, "/v1/financials/express", "["+raw+","+strings.Replace(raw, "20260227", "20251230", 1)+"]")
	q := qs.BusinessQuery{ID: requested.ID, PeriodEnd: "2025-12-31"}
	r, err := gc.Query(t.Context(), c, qs.ExpressEndpoint(), selection, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 1 {
		t.Fatal(r, err)
	}
	x := r.Records[0].Value
	if x.UpdateFlag != "1" || x.Assets.Number.String() != "125000000" || x.NetProfit.Unit != model.UnitCurrency || x.NetProfit.Number.String() != "-10.50" || x.DilutedROE.Unit != model.UnitPercent || x.Revenue.Missing == "" || x.BookValuePerShare.Number.Sign() != 0 {
		t.Fatal(x)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}
