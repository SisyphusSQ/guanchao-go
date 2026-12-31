// 用自编的同版季报做余额核对。金额、证券和披露均为示意。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func line(a finance.Account, raw string, unit model.Unit) finance.Line {
	return finance.Line{Label: a.Label(), Raw: raw, Column: finance.Current, Currency: model.CurrencyCNY, Unit: unit}
}

func run() error {
	k := finance.ReportKey{
		ID:       model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"},
		Period:   model.DateRange{Start: "2024-01-01", End: "2024-03-31"},
		Standard: "example", Scope: finance.Consolidated, Currency: model.CurrencyCNY,
	}
	sheet := func(kind finance.Kind, lines ...finance.Line) finance.Sheet {
		return finance.Sheet{Filing: finance.Filing{Report: k, Kind: kind, Version: "v1", Reference: "sample-1", Published: model.Publication{Day: "2024-04-12", Zone: "Asia/Shanghai"}}, Lines: lines}
	}
	book, err := finance.NewBook("my-reports", []finance.Sheet{
		sheet(finance.BalanceSheet,
			line(finance.Assets, "1.25", model.UnitTenThousand),
			line(finance.Liabilities, "7500", model.UnitCurrency),
			line(finance.Equity, "5000", model.UnitCurrency)),
		sheet(finance.IncomeStatement, line(finance.Revenue, "2800", model.UnitCurrency)),
		sheet(finance.CashFlowStatement, line(finance.OperatingCash, "-95", model.UnitCurrency)),
	})
	if err != nil {
		return err
	}
	c := guanchao.NewClient()
	if err := book.RegisterSnapshots(c); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "my-reports", Method: model.MethodCustom}
	q := finance.SnapshotQuery{Report: k, AsOf: time.Date(2024, 4, 13, 0, 0, 0, 0, time.UTC)}
	r, err := guanchao.Query(context.Background(), c, finance.SnapshotEndpoint(), sel, q)
	if err != nil {
		return err
	}
	if r.Empty() {
		return fmt.Errorf("尚无可见版本")
	}
	s := r.Records[0].Value
	values := make(map[finance.Account]model.Decimal)
	for _, a := range []finance.Account{finance.Assets, finance.Liabilities, finance.Equity, finance.Revenue, finance.OperatingCash} {
		item, ok := s.Highlights[a]
		if !ok {
			return fmt.Errorf("未提供 %s", a)
		}
		if item.Amount == nil {
			return fmt.Errorf("%s 无金额 %s", a, item.Source.Absence)
		}
		values[a] = *item.Amount.Normalized.Number
		fmt.Println(s.Filings[a.Kind()].Reference, s.Version, item.Source.Label, item.Source.Raw, item.Source.Unit, values[a], k.Currency)
	}
	total, err := values[finance.Liabilities].Add(values[finance.Equity])
	if err != nil {
		return err
	}
	if total.Cmp(values[finance.Assets]) != 0 {
		return fmt.Errorf("资产与负债、权益之和不符")
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
