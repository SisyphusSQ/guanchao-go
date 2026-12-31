// 用六份合成的年初至今报表复算单季和滚动十二个月收入。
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

func run() error {
	k := finance.ReportKey{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"},
		Currency: model.CurrencyCNY, Scope: finance.Consolidated, Standard: "example"}
	var sheets []finance.Sheet
	for _, row := range []struct {
		start, end, release model.Date
		raw                 string
	}{
		{"2023-01-01", "2023-03-31", "2023-04-10", "100"},
		{"2023-01-01", "2023-06-30", "2023-08-10", "300"},
		{"2023-01-01", "2023-09-30", "2023-10-10", "600"},
		{"2023-01-01", "2023-12-31", "2024-03-10", "1000"},
		{"2024-01-01", "2024-03-31", "2024-04-10", "160"},
		{"2024-01-01", "2024-06-30", "2024-08-10", "400"},
	} {
		k.Period = model.DateRange{Start: row.start, End: row.end}
		f := finance.Filing{Report: k, Kind: finance.IncomeStatement, Version: "v1", Reference: "example-" + string(row.end),
			Published: model.Publication{Day: row.release, Zone: "Asia/Shanghai"}}
		line := finance.Line{Column: finance.Current, Label: "营业收入", Raw: row.raw, Unit: model.UnitCurrency, Currency: k.Currency}
		sheets = append(sheets, finance.Sheet{Filing: f, Lines: []finance.Line{line}})
	}
	b, err := finance.NewBook("my-reports", sheets)
	if err != nil {
		return err
	}
	client := guanchao.NewClient()
	if err := b.RegisterPeriods(client); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "my-reports", Method: model.MethodCompute}
	q := finance.PeriodQuery{Report: k, Account: finance.Revenue, AsOf: time.Date(2024, 8, 11, 0, 0, 0, 0, time.UTC),
		Metrics: []finance.PeriodMetric{finance.Quarter, finance.YearToDate, finance.TTM, finance.YoY, finance.QoQ, finance.YTDYoY}}
	r, err := guanchao.Query(context.Background(), client, finance.PeriodEndpoint(), sel, q)
	for _, rec := range r.Records {
		m := rec.Value
		switch {
		case m.Issue != "":
			fmt.Println(m.Metric, m.Issue)
		case m.Rate != nil:
			fmt.Println(m.Metric, "ratio", m.Rate)
		default:
			fmt.Println(m.Metric, m.Current.Period.Start, m.Current.Period.End, m.Current.Number, m.Current.Currency)
		}
	}
	for _, failure := range r.Failures {
		fmt.Println("不可计算", failure.Object)
	}
	return err
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
