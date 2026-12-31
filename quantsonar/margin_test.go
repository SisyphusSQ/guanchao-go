package quantsonar_test

import (
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestMarginDetails(t *testing.T) {
	const row = `{"symbol":"600000.SH","trade_date":"20250919","rzye":9007199254740993,"rzmre":0,"rzche":-1.2,"rqyl":45,"rqmcl":20,"rqchl":1,"rqye":null}`
	q := flow.TradingDayQuery{ID: requested.ID, Day: "2025-09-19", ConfirmedCNY: true}
	get := func(body string) (model.Result[flow.ReportedMargin], error) {
		c := metricClient(t, qs.Margins, "/v1/market/margin", "trade_date", "20250919", "["+body+"]")
		return gc.Query(t.Context(), c, flow.ReportedMarginEndpoint(), selection, q)
	}
	result, err := get(row)
	if !errors.Is(err, flow.ErrMarginCoverage) || len(result.Records) != 1 || result.Meta.Collected == nil {
		t.Fatal(err, result)
	}
	r := result.Records[0].Value
	f := r.Fields
	if _, ok := f[flow.MarginBalance]; ok || len(f) != 7 || f[flow.FinancingBalance].Number.String() != "9007199254740993" || f[flow.FinancingBought].Number.Sign() != 0 ||
		f[flow.FinancingRepaid].Number.String() != "-1.2" || f[flow.LendingRemaining].Unit != model.UnitShare || f[flow.LendingBalance].Missing != model.MissingEmpty || f[flow.LendingBalance].Currency != model.CurrencyCNY {
		t.Fatal(f)
	}
	proof := flow.MarginInput{ID: &q.ID, Venue: q.ID.Venue, Date: q.Day, Scope: flow.MarginScope{Code: "sample", Currency: model.CurrencyCNY}, Membership: flow.MarginRemoved}
	if _, err := r.WithDisclosure(proof); err == nil {
		t.Fatal("不能把收到时间当作披露")
	}
	proof.Published = model.Publication{Day: "2025-09-20", Zone: "Asia/Shanghai"}
	m, err := r.WithDisclosure(proof)
	if err != nil || m.Membership != flow.MarginRemoved || m.Fields[flow.LendingSold].Number.String() != "20" {
		t.Fatal(m, err)
	}
	proof.Date = "2025-09-18"
	if _, err := r.WithDisclosure(proof); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body string
		want error
		keep int
	}{
		{"", model.ErrNotCovered, 0}, {row + "," + row, gc.ErrKeyConflict, 2},
		{row + "," + strings.Replace(row, ".SH", ".SZ", 1), model.ErrProtocol, 1},
		{strings.Replace(row, "20250919", "20250918", 1), model.ErrInvalidTime, 0},
		{strings.Replace(row, ":45", ":-45", 1), model.ErrInvalidValue, 0},
	} {
		got, err := get(tc.body)
		if !errors.Is(err, tc.want) || len(got.Records) != tc.keep {
			t.Fatal(got, err)
		}
	}
}
