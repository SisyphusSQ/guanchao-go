package lixinger_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestAllotment(t *testing.T) {
	c, n := setup(t, lx.Allotments, 200, `{"code":1,"data":[
 {"date":"2025-01-01T16:00:00Z","exDate":"2025-02-11","stockCode":"300750","currency":"CNY","allotmentRatio":3,"allotmentPrice":6.80,"allotmentShares":null,"other":true},
 {"date":"2025-01-02","allotmentShares":0},
 {"date":"2024-12-14","allotmentPrice":2.5},
 {"date":"2025-01-06","stockCode":"300751","allotmentRatio":1}] }`)
	if _, err := gc.Query(t.Context(), c, lx.EquityChangeEndpoint(), sel, ask); err == nil || *n != 0 {
		t.Fatal("不可混用产品权限")
	}
	r, err := gc.Query(t.Context(), c, lx.AllotmentEndpoint(), sel, ask)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrInvalidTime) || len(r.Records) != 2 || len(r.Failures) != 2 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Announced != "2025-01-02" || a.ExDate != "2025-02-11" || a.Price.String() != "6.80" || a.Currency != "CNY" || a.Ratio.String() != "3" || a.Issued != nil || !a.Echoed || b.Echoed || b.Issued == nil || b.Issued.Sign() != 0 || b.Ratio != nil || b.Price != nil || b.Currency != "" {
		t.Fatal("日期或单位混用", a, b)
	}
}

func TestAllotmentLimit(t *testing.T) {
	c, _ := setup(t, lx.Allotments, 200, `{"code":1,"data":[
 {"date":"2025-01-02","allotmentShares":12345678.0001},{"date":"2025-01-03","allotmentShares":-1},
 {"date":"2025-01-04","allotmentRatio":"0.3"},{"date":"2025-01-05","quantity":1},{"date":"2025-01-06","exDate":"2025-01-07"}]}`)
	r, err := gc.Query(t.Context(), c, lx.AllotmentEndpoint(), sel, ask)
	if !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrData) || len(r.Records) != 2 || r.Records[0].Value.Issued.String() != "12345678.0001" {
		t.Fatal(r, err)
	}
}
