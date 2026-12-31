package quantsonar_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestAnalystReport(t *testing.T) {
	q := qs.AnalystQuery{ID: requested.ID, ConfirmedCNY: true, Dates: model.DateRange{Start: "2025-01-01", End: "2025-01-31"}}
	c := metricClient(t, qs.AnalystReports, "/v1/financials/analyst-reports", "start_date", "20250101", `[
    {"symbol":"600000.SH","report_date":"20250101","org_name":"机构甲","report_title":"研究","author_name":"作者","rating":"优于行业","quarter":"2025Q4","eps":-0.2,"np":-123.56,"rd":0,"create_time":"2025-02-01 09:30:00"},
    {"symbol":"600000.SH","report_date":"20250101","org_name":"机构甲","report_title":"研究","quarter":"2026Q4","eps":0,"op_rt":8,"np":null},
    {"symbol":"600000.SH","report_date":"20250131","org_name":"机构甲","report_title":"研究","quarter":"2025Q4","eps":1.22,"rating":"上调","min_price":8.1,"max_price":10.5},
    {"symbol":"600000.SH","report_date":"20250201","org_name":"机构乙"},
    {"symbol":"600000.SH","report_date":"20250101","org_name":"机构乙","min_price":12,"max_price":7},
    {"symbol":"000001.SZ","report_date":"20250101","org_name":"机构乙"}
    ]`)
	r, err := gc.Query(t.Context(), c, qs.AnalystReportEndpoint(), selection, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrProtocol) || len(r.Records) != 3 || len(r.Failures) != 3 || r.Meta.Collected == nil {
		t.Fatal(err, r)
	}
	a, b, d := r.Records[0].Value, r.Records[1].Value, r.Records[2].Value
	if a.Institution != "机构甲" || a.Rating != "优于行业" || a.EPS.Number.String() != "-0.2" || a.EPS.Unit != model.UnitCurrency || a.NetProfit.Unit != model.UnitTenThousand || a.NetProfit.Currency != "CNY" || a.DividendYield.Sign() != 0 || a.Updated != "2025-02-01 09:30:00" {
		t.Fatal(a)
	}
	if b.EPS.Number.Sign() != 0 || b.Rating != "" || b.NetProfit.Missing != model.MissingEmpty || b.Quarter != "2026Q4" || d.Quarter != a.Quarter || d.MinPrice.String() != "8.1" || d.EPS.Number.String() != "1.22" {
		t.Fatal(b, d)
	}
	q.ConfirmedCNY = false
	if _, err := gc.Query(t.Context(), c, qs.AnalystReportEndpoint(), selection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}
