package lixinger_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestFundSizeBalances(t *testing.T) {
	q := lx.FundDailyQuery{Code: "161725", Days: []model.Date{"2025-01-02", "2025-01-03"}, Currency: "CNY", Limit: 4}
	c, n := dailyClient(t, q, lx.FundSizes, `[{"date":"2025-01-03T00:00:00+08:00","et_shares":90.5,"et_as":190},{"stockCode":"161725","date":"2025-01-02","s":100.1,"as":206,"et_shares":0,"et_as":0}]`)
	r, err := gc.Query(t.Context(), c, lx.FundSizeEndpoint(), sel, q)
	if !errors.Is(err, model.ErrUnitMismatch) || !errors.Is(err, fund.ErrMissingSize) || !errors.Is(err, model.ErrPartial) || *n != 1 || len(r.Records) != 2 {
		t.Fatal(*n, r, err)
	}
	before, last := r.Records[0].Value, r.Records[1].Value
	if !before.Echoed || before.TotalShares.String() != "100.1" || before.TotalAssets.String() != "206" || before.ExchangeShares.Sign() != 0 || last.TotalShares != nil {
		t.Fatal(before, last)
	}
	s, err := last.Measure(fund.Exchange, model.UnitFundShare, model.UnitCurrency)
	if err != nil || s.Shares.Number.String() != "90.5" || s.Assets.Number.String() != "190" || s.Assets.Currency != "CNY" {
		t.Fatal(s, err)
	}
	if _, err = last.Measure(fund.OffExchange, model.UnitFundShare, model.UnitCurrency); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err = last.Measure("", model.UnitShare, model.UnitCurrency); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal(err)
	}
}
