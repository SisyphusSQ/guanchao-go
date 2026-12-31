package lixinger_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestHolderNumber(t *testing.T) {
	c, n := setup(t, lx.ShareholderNumbers, 200, `{"code":1,"data":[{"date":"2025-01-15","total":124,"shareholdersNumberChangeRate":-0.002,"spc":0},{"date":"2025-01-16","num":120},{"date":"2025-01-17","total":2.5},{"date":"2025-01-19","declarationDate":"2025-01-18","total":15}]}`)
	r, err := gc.Query(t.Context(), c, lx.ShareholderNumberEndpoint(), sel, ask)
	if *n != 1 || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 3 || !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if v.Date != "2025-01-15" || v.Announced != "" || v.Total != 124 || v.ChangeRate.String() != "-0.002" || v.PriceChange.Sign() != 0 || v.Echoed {
		t.Fatal(v)
	}
}

func TestHolderPools(t *testing.T) {
	const rows = `{"code":1,"data":[{"date":"2025-01-31","declarationDate":"2025-03-12","name":"样本甲","property":"普通","holdings":125,"capitalization":1000,"proportionOfCapitalization":0.125,"outstandingSharesA":500,"proportionOfOutstandingSharesA":0.25},{"date":"2025-01-31","name":"样本乙","holdings":5}]}`
	for _, tc := range []struct {
		p            lx.Product
		ep           *gc.Endpoint[lx.Query, lx.HolderRow]
		denom, ratio string
	}{
		{lx.MajorityShareholders, lx.MajorityShareholderEndpoint(), "1000", "0.125"},
		{lx.UnrestrictedShareholders, lx.UnrestrictedShareholderEndpoint(), "500", "0.25"},
	} {
		c, n := setup(t, tc.p, 200, rows)
		r, err := gc.Query(t.Context(), c, tc.ep, sel, ask)
		if *n != 1 || err != nil || len(r.Records) != 2 {
			t.Fatal(err, r)
		}
		first, last := r.Records[0].Value, r.Records[1].Value
		if first.Announced != "2025-03-12" || first.Name != "样本甲" || first.Table != tc.p || first.Shares.String() != "125" || first.Denominator.String() != tc.denom || first.Ratio.String() != tc.ratio || last.Announced != "" || last.Denominator != nil || last.Ratio != nil {
			t.Fatal(first, last)
		}
	}
}

func TestHolderNoSubstitution(t *testing.T) {
	c, n := setup(t, lx.UnrestrictedShareholders, 200, `{"code":1,"data":[{"date":"2025-01-01","name":"甲","holdings":500,"capitalization":1000},{"date":"2025-01-02","name":"乙","holdings":5,"outstandingSharesA":2},{"date":"2024-12-31","name":"丙","holdings":10},{"date":"2025-01-02","name":"丁","holdings":null},{"date":"2025-01-25","name":"戊","stockCode":"600000","holdings":10}]}`)
	if _, err := gc.Query(t.Context(), c, lx.MajorityShareholderEndpoint(), sel, ask); err == nil || *n != 0 {
		t.Fatal(err, *n)
	}
	r, err := gc.Query(t.Context(), c, lx.UnrestrictedShareholderEndpoint(), sel, ask)
	if !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Denominator != nil || *n != 1 {
		t.Fatal(err, r)
	}
}

func TestHolderInvalidRatio(t *testing.T) {
	c, _ := setup(t, lx.MajorityShareholders, 200, `{"code":1,"data":[{"date":"2025-01-31","name":"甲","holdings":5,"proportionOfCapitalization":-0.05},{"date":"2025-01-31","declarationDate":"2025-01-31","name":"乙","holdings":3}]}`)
	r, err := gc.Query(t.Context(), c, lx.MajorityShareholderEndpoint(), sel, ask)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrData) || len(r.Records) != 1 || r.Records[0].Value.Name != "乙" {
		t.Fatal(r, err)
	}
}
