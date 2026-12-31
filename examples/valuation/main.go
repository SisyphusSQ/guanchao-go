// 用自编季度报表、收盘价和股份结构复算七项估值。原始来源由调用方提供。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func published(day model.Date) model.Publication {
	return model.Publication{Day: day, Zone: "Asia/Shanghai"}
}

func quantity(n int64) model.Value {
	d := model.DecimalFromInt(n)
	return model.Value{Number: &d, Unit: model.UnitTenThousandShares}
}

func cash(n int64) model.Value {
	d := model.DecimalFromInt(n)
	return model.Value{Number: &d, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
}

func line(a finance.Account, raw string) finance.Line {
	return finance.Line{Label: a.Label(), Column: finance.Current, Raw: raw, Unit: model.UnitTenThousand, Currency: model.CurrencyCNY}
}

func statements(id model.InstrumentID) (*finance.Book, finance.ReportKey, error) {
	k := finance.ReportKey{ID: id, Currency: model.CurrencyCNY, Scope: finance.Consolidated, Standard: "example"}
	var sheets []finance.Sheet
	for _, r := range []struct {
		end, release               model.Date
		profit, revenue, operating string
	}{
		{"2023-03-31", "2023-04-19", "2", "10", "3"},
		{"2023-06-30", "2023-08-25", "4", "20", "6.5"},
		{"2023-09-30", "2023-10-28", "6.5", "40", "10"},
		{"2023-12-31", "2024-03-20", "10", "60", "15"},
	} {
		k.Period = model.DateRange{Start: "2023-01-01", End: r.end}
		appendSheet := func(kind finance.Kind, lines ...finance.Line) {
			f := finance.Filing{Report: k, Kind: kind, Version: "first", Reference: "example-" + string(r.end), Published: published(r.release)}
			sheets = append(sheets, finance.Sheet{Filing: f, Lines: lines})
		}
		appendSheet(finance.IncomeStatement, line(finance.ParentProfit, r.profit), line(finance.Revenue, r.revenue))
		appendSheet(finance.CashFlowStatement, line(finance.OperatingCash, r.operating))
		if r.end == "2023-12-31" {
			appendSheet(finance.BalanceSheet, line(finance.ParentEquity, "40"))
		}
	}
	b, err := finance.NewBook("reports", sheets)
	return b, k, err
}

func run() error {
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}
	day := model.Date("2024-04-18")
	reports, k, err := statements(id)
	if err != nil {
		return err
	}
	change := equity.CapitalChange{
		Disclosure: equity.Disclosure{ID: id, PlanID: "anchor", Version: "v1", Published: published("2024-04-10"), Reference: "register-1"},
		Class:      equity.AShare, Scope: equity.Unrestricted, Mode: equity.Snapshot, Effective: "2024-04-10", Through: day, Reason: "股本表",
		ShareCounts: equity.ShareCounts{Total: quantity(10), ClassTotal: quantity(10), Circulating: quantity(6), Restricted: quantity(4)},
	}
	capital, err := equity.NewCapitalBook("register", []equity.CapitalChange{change}, nil)
	if err != nil {
		return err
	}
	base := model.DecimalFromInt(10)
	actions, err := equity.NewBook("notice", []equity.Plan{{
		Disclosure: equity.Disclosure{ID: id, PlanID: "cash", Version: "v1", Published: published("2024-03-28"), Reference: "cash-1"},
		Stage:      equity.Implemented, Actions: []equity.Action{{Kind: equity.CashDividend, Tax: equity.Gross, Base: &base, Amount: cash(3), Dates: equity.Dates{Ex: "2024-04-02"}}},
	}})
	if err != nil {
		return err
	}
	q := finance.ValuationQuery{
		ValuationKey: finance.ValuationKey{ID: id, Date: day, Currency: model.CurrencyCNY},
		AsOf:         time.Date(2024, 4, 19, 1, 0, 0, 0, time.UTC),
		Metrics:      []finance.ValuationMetric{finance.MarketCap, finance.FloatCap, finance.PE, finance.PB, finance.PS, finance.PCF, finance.DividendYield},
	}
	in := finance.PricingInputs{
		Price: finance.ClosingPrice{ID: id, Date: day, Class: equity.AShare, Basis: stock.Unadjusted, Status: stock.Final, Close: cash(12),
			Trading: security.NoHalt, Published: published(day), Reference: "close-1"},
		Report: k, Statements: reports, Capital: capital, FloatScope: equity.Unrestricted, Actions: actions,
		Cash: &finance.DividendCoverage{ID: id, Class: equity.AShare, Dates: model.DateRange{Start: "2023-04-19", End: day}, Published: published(day), Reference: "schedule-1"},
	}
	r, err := finance.Reprice(context.Background(), q, in)
	for _, row := range r.Result.Records {
		e := row.Value
		if e.Value != nil {
			fmt.Println(e.Metric, e.Value.Number, e.Value.Unit, e.Value.Currency)
		}
	}
	for _, failure := range r.Result.Failures {
		fmt.Println(failure.Object, failure.Err.Kind)
	}
	if err != nil {
		return err
	}

	// 另一种独立输入只有当日有效总量，没有流通与限售拆分。
	limited := finance.PricingInputs{Price: in.Price, Totals: &finance.ClosingTotals{
		ID: id, Date: day, Class: equity.AShare, Total: quantity(10), ClassTotal: quantity(10),
		Published: published(day), Version: "v1", Reference: "closing-register",
	}}
	q.Metrics = []finance.ValuationMetric{finance.MarketCap, finance.FloatCap}
	partial, err := finance.Reprice(context.Background(), q, limited)
	for _, row := range partial.Result.Records {
		if e := row.Value; e.Value != nil {
			fmt.Println("仅总量", e.Metric, e.Value.Number, e.Value.Unit, e.Value.Currency)
		}
	}
	for _, failure := range partial.Result.Failures {
		fmt.Println("未计算", failure.Object, failure.Err.Kind)
	}
	if errors.Is(err, model.ErrPartial) && errors.Is(err, model.ErrNotCovered) &&
		len(partial.Result.Failures) == 1 && len(partial.Result.Records) == 1 && partial.Result.Records[0].Value.Metric == finance.MarketCap {
		return nil
	}
	return err
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
