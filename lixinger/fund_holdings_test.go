package lixinger_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestFundHoldingsKeepDistinctRegions(t *testing.T) {
	q := lx.FundHoldingQuery{Code: "161725", Day: "2025-12-31", Limit: 4}
	c, n := dailyClient(t, lx.FundDailyQuery{Code: q.Code, Days: []model.Date{q.Day}, Limit: q.Limit}, lx.FundHoldings, `[
        {"date":"2025-12-30T16:00:00Z","stockCode":"000001","stockAreaCode":"cn","holdings":160,"marketCap":500.20,"netValueRatio":0.0123},
        {"date":"2025-12-31","stockCode":"000001","stockAreaCode":"hk","holdings":0,"netValueRatio":null},
        {"date":"2025-09-30","stockCode":"000002","stockAreaCode":"cn"},
        {"date":"2025-12-31","stockCode":"000003","stockAreaCode":"cn","holdings":"bad"}
    ]`)
	r, err := gc.Query(t.Context(), c, lx.FundHoldingEndpoint(), sel, q)
	if *n != 1 || len(r.Records) != 2 || !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrUnitMismatch) || !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrProtocol) || errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(*n, r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Code != q.Code || a.Stock.Code != "000001" || a.Stock.Market != "cn" || a.Holdings.String() != "160" || a.MarketCap.String() != "500.20" || a.NetValueRatio.String() != "0.0123" || b.Stock.Market != "hk" || b.Holdings.Sign() != 0 || b.MarketCap != nil || b.NetValueRatio != nil || r.Meta.Collected == nil {
		t.Fatal(a, b)
	}
}

func TestFundHoldingsDuplicateAndEmpty(t *testing.T) {
	q := lx.FundHoldingQuery{Code: "012414", Day: "2025-12-31", Limit: 10}
	for _, test := range []struct {
		body string
		want error
		n    int
	}{
		{`[]`, model.ErrNotCovered, 0},
		{`[{"date":"2025-12-31","stockCode":"000001","stockAreaCode":"cn","marketCap":-4},{"date":"2025-12-31","stockCode":"000001","stockAreaCode":"cn"}]`, model.ErrVersionConflict, 2},
	} {
		c, n := dailyClient(t, lx.FundDailyQuery{Code: q.Code, Days: []model.Date{q.Day}, Limit: q.Limit}, lx.FundHoldings, test.body)
		r, err := gc.Query(t.Context(), c, lx.FundHoldingEndpoint(), sel, q)
		if *n != 1 || len(r.Records) != test.n || !errors.Is(err, test.want) || test.n > 0 && !errors.Is(err, model.ErrInvalidValue) {
			t.Fatal(*n, r, err)
		}
	}
}
