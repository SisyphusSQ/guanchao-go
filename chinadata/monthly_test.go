package chinadata_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	cd "github.com/SisyphusSQ/guanchao-go/v2/chinadata"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func envelope(product cd.Product, publisher, unit, points string) string {
	return fmt.Sprintf(`{"success":true,"data":{"id":%q,"slug":%q,"title":"Synthetic","description":"Fixture","unit":%q,"source":%q,"frequency":"monthly","isComparison":false,"extension":"ok","data":[%s]}}`, product, product, unit, publisher, points)
}

func query(t *testing.T, p cd.Product, body string, months ...string) (model.Result[cd.Observation], error) {
	t.Helper()
	collected, _ := model.ParseInstant("2025-08-01T00:00:00+08:00")
	return cd.ReadMonthly(t.Context(), []byte(body), p, months, collected)
}

const (
	nbs     = "National Bureau of Statistics"
	pbc     = "People's Bank of China"
	hundred = "100 Million CNY"
)

func TestMonthly(t *testing.T) {
	for _, tc := range []struct {
		product              cd.Product
		publisher, unit, raw string
		to                   model.Unit
		want                 string
		flow                 bool
	}{
		{cd.M1YoY, nbs, "% YoY", "-2.35", model.UnitBasisPoint, "-235", false},
		{cd.M2Balance, pbc + " (PBC)", hundred, "123456.7500", model.UnitCurrency, "12345675000000", false},
		{cd.TSFStock, pbc, "Trillion RMB", "1.2", model.UnitCurrency, "1200000000000", false},
		{cd.TSFFlow, pbc, hundred, "0", model.UnitCurrency, "0", true},
		{cd.NewRMBLoans, pbc, hundred, "-0.01", model.UnitCurrency, "-1000000", true},
	} {
		t.Run(string(tc.product), func(t *testing.T) {
			body := envelope(tc.product, tc.publisher, tc.unit, `{"date":"2024-02","value":`+tc.raw+`,"other":0}`)
			r, err := query(t, tc.product, body, "2024-02")
			if err != nil || len(r.Records) != 1 || r.Meta.Source != cd.Source || r.Meta.Method != model.MethodFile || r.Meta.Collected == nil || r.Meta.Collected.String() != "2025-08-01T00:00:00+08:00" || r.Meta.Precision != model.PrecisionUnknown {
				t.Fatal(r, err)
			}
			v := r.Records[0].Value
			start := model.Date("2024-02-29")
			if tc.flow {
				start = "2024-02-01"
			}
			if v.Product != tc.product || v.Source != tc.publisher || v.RawUnit != tc.unit || v.Zone != "Asia/Shanghai" || v.FromYTD != tc.flow ||
				v.Period.Start != start || v.Period.End != "2024-02-29" || v.Reported.Number.String() != tc.raw {
				t.Fatal(v)
			}
			c, err := v.Reported.Convert(tc.to, nil)
			expected, _ := model.ParseDecimal(tc.want)
			if err != nil || c.Normalized.Number.Cmp(expected) != 0 || (tc.to == model.UnitCurrency && c.Normalized.Currency != model.CurrencyCNY) {
				t.Fatal(c, err)
			}
		})
	}
}

func TestGaps(t *testing.T) {
	body := envelope(cd.TSFFlow, pbc, hundred, `
        {"date":"2025-01","value":0},{"date":"2025-02","value":null},
        {"date":"2025-04","value":7},{"date":"2025-04","value":6},
        {"date":"2025-05","value":-7},{"date":"2025-06"},{"date":"2025-07","value":"3"}`)
	r, err := query(t, cd.TSFFlow, body, "2025-05", "2025-04", "2025-03", "2025-02", "2025-01", "2025-06", "2025-07", "2025-08")
	for _, cause := range []error{model.ErrPartial, gc.ErrKeyConflict, macro.ErrPeriod, macro.ErrMissingValue, model.ErrNotCovered, model.ErrProtocol, model.ErrParse} {
		if !errors.Is(err, cause) {
			t.Fatalf("缺 %v，得到 %v", cause, err)
		}
	}
	if len(r.Failures) != 6 || len(r.Records) != 3 || r.Records[0].Value.Reported.Number.Sign() != -1 ||
		r.Records[1].Value.Reported.Missing != model.MissingEmpty || r.Records[2].Value.Reported.Number.Sign() != 0 {
		t.Fatal(r)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	out, err := query(t, cd.TSFFlow, body, "2026-01")
	if out.Completeness != model.NotCovered || !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(out, err)
	}
}

func TestRejectWrongDataset(t *testing.T) {
	good := envelope(cd.TSFStock, pbc, "Trillion RMB", `{"date":"2025-01","value":1}`)
	for _, tc := range []struct {
		old, new string
		want     error
	}{
		{`"success":true`, `"success":false`, model.ErrProtocol},
		{`"id":"china-tsf-stock"`, `"id":"china-tsf-flow"`, model.ErrProtocol},
		{`"slug":"china-tsf-stock"`, `"slug":"other"`, model.ErrProtocol},
		{`"monthly"`, `"yearly"`, model.ErrProtocol},
		{pbc, nbs, model.ErrProtocol},
		{"Trillion RMB", hundred, model.ErrUnitMismatch},
		{`"isComparison":false`, `"isComparison":true`, model.ErrProtocol},
		{`"value":1`, `"value":-1`, model.ErrInvalidValue},
		{`"value":1`, `"value":1,"value":2`, model.ErrParse},
		{`}]}}`, `}`, gc.ErrTruncated},
	} {
		r, err := query(t, cd.TSFStock, strings.Replace(good, tc.old, tc.new, 1), "2025-01")
		if len(r.Records) != 0 || !errors.Is(err, tc.want) {
			t.Errorf("替换 %s 后不符 %v %v", tc.old, r, err)
		}
	}
}

func TestSnapshotScope(t *testing.T) {
	raw := []byte(envelope(cd.TSFStock, pbc, "Trillion RMB", `{"date":"2024-02","value":1},{"date":"2024-03","value":2}`))
	received, _ := model.ParseInstant("2024-02-28T16:00:00Z")
	r, err := cd.ReadMonthly(t.Context(), raw, cd.TSFStock, []string{"2024-02", "2024-03"}, received)
	if !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Month != "2024-02" {
		t.Fatal(r, err)
	}
	for _, months := range [][]string{nil, {"2024-02", "2024-02"}, {"2024-13"}} {
		if _, err := cd.ReadMonthly(t.Context(), raw, cd.TSFStock, months, received); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
	}
	if _, err := cd.ReadMonthly(t.Context(), raw, cd.TSFStock, []string{"2024-02"}, model.Instant{}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := cd.ReadMonthly(ctx, raw, cd.TSFStock, []string{"2024-02"}, received); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestOnlineSuspended(t *testing.T) {
	for _, name := range []string{"macro.m1_yoy", "macro.m2_balance", "macro.tsf_stock", "macro.tsf_flow", "macro.new_rmb_loans"} {
		path := admission.Path{Source: cd.Source, Market: model.MarketCN, Capability: name, Granularity: "month", Mode: admission.Online}
		if _, err := admission.Builtin().Check(path, admission.PersonalResearch); !errors.Is(err, admission.ErrSuspended) {
			t.Fatal(name, err)
		}
	}
}
