package lixinger_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestMajorChangeReports(t *testing.T) {
	c, n := setup(t, lx.MajorChanges, 200, `{"code":1,"data":[
 {"stockCode":"300750","date":"2025-01-10","shareholderName":"甲","changeQuantity":-150,"quantityHeldAfterChange":0,"sharesChangeRatio":-0.000002,"avgPrice":22.125,"sharesChangeAmount":-3318.75},
 {"date":"2025-01-10","shareholderName":"乙","changedShares":25},
 {"date":"2025-01-11","shareholderName":"丙","changeQuantity":10,"priceFloor":12,"priceCeiling":9},
 {"stockCode":"300751","date":"2025-01-11","shareholderName":"丁","changeQuantity":10}]}`)
	if _, err := gc.Query(t.Context(), c, lx.ExecutiveChangeEndpoint(), sel, ask); err == nil || *n != 0 {
		t.Fatal("产品混用")
	}
	r, err := gc.Query(t.Context(), c, lx.MajorChangeEndpoint(), sel, ask)
	if *n != 1 || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 3 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Changed.String() != "-150" || v.After.Sign() != 0 || v.ChangeRatio.String() != "-0.000002" || v.PriceFloor != nil || v.AveragePrice.String() != "22.125" || v.Amount.String() != "-3318.75" || !v.Echoed {
		t.Fatal(v)
	}
}
func TestExecutiveShareholder(t *testing.T) {
	c, _ := setup(t, lx.ExecutiveChanges, 200, `{"code":1,"data":[
 {"date":"2025-01-01T16:00:00Z","shareholderName":"甲","executiveName":"乙","duty":"董事","relationBetweenES":"配偶","beforeChangeShares":12,"changedShares":-4,"afterChangeShares":8,"changeReason":"集中竞价","sharesChangeAmount":-41.500000000000001},
 {"date":"2025-01-20","shareholderName":"丙","changedShares":12,"changeReason":5}]}`)
	r, err := gc.Query(t.Context(), c, lx.ExecutiveChangeEndpoint(), sel, ask)
	if err != nil || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Date != "2025-01-02" || v.Shareholder != "甲" || v.Executive != "乙" || v.Relationship != "配偶" || v.Reason != "集中竞价" || v.Amount.String() != "-41.500000000000001" || v.Changed.String() != "-4" || r.Records[1].Value.Reason != "5" {
		t.Fatal(v)
	}
}
func TestSharePledgeRelease(t *testing.T) {
	c, _ := setup(t, lx.SharePledges, 200, `{"code":1,"data":[
 {"date":"2025-01-25","pledgor":"甲","pledgee":"乙","pledgeAmount":200,"pledgeDischargeAmount":10,"pledgeStartDate":"2024-11-01","pledgeEndDate":"2025-03-31","pledgeDischargeDate":"2025-01-23","isPledgeRepurchaseTransactions":false,"accumulatedPledgePercentageOfTotalEquity":0.03},
 {"date":"2025-01-25","pledgor":"丙","pledgeAmount":300,"pledgeStartDate":"2025-01-25"},
 {"date":"2025-01-16","pledgor":"乙","pledgeStartDate":"2025-01-17","pledgeDischargeDate":"2025-01-15"}]}`)
	r, err := gc.Query(t.Context(), c, lx.SharePledgeEndpoint(), sel, ask)
	if !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.End != "2025-03-31" || a.Discharged != "2025-01-23" || a.Amount.String() != "200" || a.Released.String() != "10" || a.Repurchase == nil || *a.Repurchase || a.CumulativeRatio.String() != "0.03" || b.Released != nil || b.Repurchase != nil {
		t.Fatal(a, b)
	}
}
