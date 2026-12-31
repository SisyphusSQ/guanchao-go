package lixinger_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var creditMonths = model.DateRange{Start: "2024-12-01", End: "2025-01-31"}

func TestCreditPeriods(t *testing.T) {
	q := lx.MacroQuery{Dates: creditMonths, Metrics: []string{"m.m1.t", "m.m2.c", "m.m2.t_y2y"}, Limit: 4}
	c := macroClient(t, lx.MoneySupply, q, 200, `{"code":1,"data":[
 {"date":"2024-12-30T16:00:00.000Z","m":{"m1":{"t":9007199254740993},"m2":{"t_y2y":0.081,"c":-0.123}},"y":{"m1":{"t":2}}},
 {"date":"2025-01-31","areaCode":"cn","m":{"m1":{"t":12},"m2":{"c":0,"t_y2y":null}}}
 ]}`)
	r, err := gc.Query(t.Context(), c, lx.MoneySupplyEndpoint(), sel, q)
	if !errors.Is(err, model.ErrNotCovered) || r.Completeness != model.Partial || len(r.Records) != 5 || len(r.Failures) != 1 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	old, now := r.Records[0].Value, r.Records[3].Value
	if old.Product != lx.MoneySupply || old.Metric != "m.m1.t" || old.Item != "m1" || old.Expression != "t" || old.Date != "2024-12-31" || old.Month != "2024-12" || old.Echoed || old.Raw.String() != "9007199254740993" || now.Raw.String() != "12" || now.Month != "2025-01" || !now.Echoed || r.Records[4].Value.Raw.Sign() != 0 {
		t.Fatal(r.Records)
	}
	if r.Failures[0].Object != "m.m2.t_y2y" || r.Failures[0].Coverage.Dates.Start != "2025-01-31" {
		t.Fatal(r.Failures)
	}
	amount, err := r.Records[1].Value.Normalize(model.UnitHundredMillion, "CNY")
	if err != nil || amount.Validate() != nil || amount.Normalized.Number.String() != "-12300000" || amount.Normalized.Currency != "CNY" {
		t.Fatal(err, amount)
	}
	ratio, err := r.Records[2].Value.Normalize(model.UnitRatio, "")
	if err != nil || ratio.Validate() != nil || ratio.Normalized.Number.String() != "8.1" {
		t.Fatal(err, ratio)
	}
	if _, err := old.Normalize(model.UnitRatio, ""); err == nil {
		t.Fatal("存量指标不接受比例")
	}
	if _, err := r.Records[2].Value.Normalize(model.UnitCurrency, "CNY"); err == nil {
		t.Fatal("同比不接受货币")
	}
}

func TestCreditSeparation(t *testing.T) {
	for _, tc := range []struct {
		p                   lx.Product
		ep                  *gc.Endpoint[lx.MacroQuery, lx.ReportedCredit]
		valid, bad, foreign string
		goodItem, badItem   string
	}{
		{lx.SocialFinancing, lx.SocialFinancingEndpoint(), "m.sf_rmbl.c", "m.sf.t", "m.rmb_l.c", "sf_rmbl", "sf"},
		{lx.RMBLoans, lx.RMBLoansEndpoint(), "m.rmb_l.c", "m.rmb_d_l.t", "m.sf_rmbl.c", "rmb_l", "rmb_d_l"},
	} {
		q := lx.MacroQuery{Dates: creditMonths, Metrics: []string{tc.valid, tc.bad}, Limit: 3}
		body := `{"code":1,"data":[{"date":"2025-01-31","m":{"` + tc.goodItem + `":{"c":2},"` + tc.badItem + `":"bad"}}]}`
		c := macroClient(t, tc.p, q, 200, body)
		for _, bad := range []string{tc.foreign, "y." + tc.goodItem + ".t", "m." + tc.goodItem + ".unsupported"} {
			wrong := q
			wrong.Metrics = []string{bad}
			if !errors.Is(gc.Check(c, tc.ep, sel, wrong), model.ErrInvalidRequest) {
				t.Fatal(bad)
			}
		}
		r, err := gc.Query(t.Context(), c, tc.ep, sel, q)
		if !errors.Is(err, model.ErrProtocol) || len(r.Records) != 1 || r.Records[0].Value.Metric != tc.valid || r.Records[0].Value.Product != tc.p || len(r.Failures) != 1 || r.Failures[0].Object != tc.bad {
			t.Fatal(r, err)
		}
	}
}

func TestCreditNoAnnualFallback(t *testing.T) {
	q := lx.MacroQuery{Dates: creditMonths, Metrics: []string{"m.sf.t"}, Limit: 3}
	for _, tc := range []struct {
		data string
		want error
	}{
		{`[{"date":"2024-12-31","y":{"sf":{"t":3}}}]`, model.ErrNotCovered},
		{`[{"date":"2024-12-31","m":null}]`, model.ErrNotCovered},
		{`[{"date":"2024-12-31","areaCode":"hk","m":{"sf":{"t":2}}}]`, model.ErrProtocol},
		{`[{"date":"2024-12-31","m":7}]`, model.ErrProtocol},
		{`[{"date":"2024-12-31T16:00:00Z","m":{"sf":{"t":1}}},{"date":"2025-01-31","m":{"sf":{"t":2}}}]`, gc.ErrKeyConflict},
	} {
		c := macroClient(t, lx.SocialFinancing, q, 200, `{"code":1,"data":`+tc.data+`}`)
		r, err := gc.Query(t.Context(), c, lx.SocialFinancingEndpoint(), sel, q)
		if !errors.Is(err, tc.want) || len(r.Records) != 0 || r.Completeness == model.Complete {
			t.Fatal(tc.want, r, err)
		}
	}
}
