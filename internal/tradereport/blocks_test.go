package tradereport_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/asharehub"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const blockRow = `{"symbol":"000001.SZ","trade_date":"20250103","buyer":"甲","seller":"乙","vol":20.01,"price":5.5,"amount":110.06}`

func TestReportedBlocks(t *testing.T) {
	body := "[" + strings.Join([]string{blockRow, blockRow, strings.Replace(blockRow, "20250103", "20250102", 1), strings.Replace(blockRow, "20.01", "null", 1)}, ",") + "]"
	for _, source := range []string{asharehub.Source, quantsonar.Source} {
		c, s := fixture(t, source, "block-trade", 200, body)
		if err := guanchao.Check(c, flow.ReportedListingEndpoint(), s, day); err == nil {
			t.Fatal("未选榜单")
		}
		r, err := guanchao.Query(t.Context(), c, flow.ReportedBlockEndpoint(), s, day)
		if !errors.Is(err, flow.ErrBlockCoverage) || !errors.Is(err, model.ErrInvalidTime) || len(r.Records) != 3 || r.Meta.Collected == nil {
			t.Fatal(err, r)
		}
		one, two, missing := r.Records[0].Value, r.Records[1].Value, r.Records[2].Value
		if one.Row != 1 || two.Row != 2 || one.Buyer != "甲" || one.Seller != "乙" || missing.Quantity.Missing != model.MissingEmpty || missing.Quantity.Number != nil {
			t.Fatal(one, two, missing)
		}
		proof := flow.BlockProof{BlockDay: flow.BlockDay{ID: day.ID, Date: day.Day}, Published: model.Publication{Zone: "Asia/Shanghai", Day: "2025-01-06"}, Basis: stock.Unadjusted}
		if source == quantsonar.Source {
			if one.Price.Unit != "" || one.Amount.Unit != "" || one.Amount.Number.String() != "110.06" {
				t.Fatal(one)
			}
			if _, err := one.BlockInput(proof); !errors.Is(err, model.ErrInvalidUnit) {
				t.Fatal(err)
			}
			proof.PriceUnit, proof.AmountUnit = model.UnitCurrency, model.UnitTenThousand
		} else {
			wrong := proof
			wrong.AmountUnit = model.UnitCurrency
			if _, err := one.BlockInput(wrong); !errors.Is(err, model.ErrUnitMismatch) {
				t.Fatal(err)
			}
		}
		proof.Evidence = "甲版第一笔"
		first, err := one.BlockInput(proof)
		if err != nil {
			t.Fatal(err)
		}
		proof.Evidence = "甲版第二笔"
		second, err := two.BlockInput(proof)
		if err != nil {
			t.Fatal(err)
		}
		proof.Date = "2025-01-02"
		if _, err := one.BlockInput(proof); !errors.Is(err, flow.ErrBlockConflict) {
			t.Fatal(err)
		}
		queryBlocks(t, first, second)
	}
}

func queryBlocks(t *testing.T, first, second flow.BlockInput) {
	t.Helper()
	dates := model.DateRange{Start: day.Day, End: day.Day}
	sel := guanchao.Selection{Source: "my-blocks", Method: model.MethodCustom}
	series := flow.BlockSeries{Venue: day.ID.Venue, Dates: dates, Complete: true, Rows: []flow.BlockInput{first, second, first}}
	src, err := flow.NewBlockSource(sel.Source, 1, series)
	if err != nil {
		t.Fatal(err)
	}
	env := guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := src.RegisterFor(c, env); err != nil {
		t.Fatal(err)
	}
	key := flow.BlockDay{ID: day.ID, Date: day.Day}
	target := flow.PremiumBase{Date: day.Day, Kind: flow.ReferenceClose}
	quote := flow.BlockQuote{ID: day.ID, Date: "2025-01-02", Kind: flow.ReferenceClose, Price: first.Price, Basis: stock.Unadjusted, Status: stock.Final, Source: "close", Published: first.Published}
	q := flow.BlockQuery{BlockRequest: flow.BlockRequest{Venue: day.ID.Venue, Dates: dates, ID: day.ID}, AsOf: time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC), Benchmarks: map[flow.BlockDay]flow.BlockBenchmark{key: {Target: target, Quote: &quote}}}
	if out, err := flow.QueryBlocks(t.Context(), c, sel, q); err != nil || !out.Result.Empty() {
		t.Fatal(err, out)
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 1)
	if _, err := flow.QueryBlocks(t.Context(), c, sel, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 1)
	out, err := flow.QueryBlocks(t.Context(), c, sel, q)
	if err != nil || len(out.Result.Records) != 2 || len(out.Duplicates) != 1 || len(out.Totals) != 1 || out.Totals[0].Count != 2 {
		t.Fatal(err, out)
	}
	for _, rec := range out.Result.Records {
		v := rec.Value
		diff, _ := model.ParseDecimal("50")
		if v.Difference == nil || v.Difference.Cmp(diff) != 0 || v.Premium.Status != flow.BenchmarkWrongDate || v.Premium.Rate != nil {
			t.Fatal(v)
		}
	}
}

func TestBlocksUnavailable(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{403, "", model.ErrUnauthorized}, {429, "", model.ErrRateLimited}, {200, "[]", model.ErrNotCovered},
		{200, "[" + strings.Replace(blockRow, "20.01", "0", 1) + "]", model.ErrInvalidValue},
	} {
		c, s := fixture(t, asharehub.Source, "block-trade", tc.status, tc.body)
		r, err := guanchao.Query(t.Context(), c, flow.ReportedBlockEndpoint(), s, day)
		if !errors.Is(err, tc.want) || len(r.Records) != 0 {
			t.Fatal(tc, err, r)
		}
	}
}
