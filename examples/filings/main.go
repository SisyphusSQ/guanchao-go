// 用自编披露重放盘后更正。未附任何真实报表或交易数据。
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
	report := finance.ReportKey{
		ID:       model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"},
		Period:   model.DateRange{Start: "2024-01-01", End: "2024-03-31"},
		Standard: "example", Scope: finance.Consolidated, Currency: model.CurrencyCNY,
	}
	first := finance.Filing{Report: report, Kind: finance.BalanceSheet, Version: "v1", Reference: "sample-1",
		Published: model.Publication{Day: "2024-04-15", Zone: "Asia/Shanghai"}}
	at, err := model.ParseInstant("2024-04-19T17:00:00+08:00")
	if err != nil {
		return err
	}
	revision := finance.Filing{Report: report, Kind: finance.BalanceSheet, Version: "v2", Replaces: "v1", Reference: "sample-2",
		Published: model.Publication{At: &at}}
	idx, err := finance.NewIndex("my-filings", []finance.Filing{revision, first})
	if err != nil {
		return err
	}
	client := guanchao.NewClient()
	if err := idx.Register(client); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "my-filings", Method: model.MethodCustom}
	for _, hour := range []int{15, 17} {
		cutoff := time.Date(2024, 4, 19, hour, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
		q := finance.FilingQuery{Report: report, Kind: finance.BalanceSheet, AsOf: cutoff}
		result, err := guanchao.Query(context.Background(), client, finance.FilingEndpoint(), sel, q)
		if err != nil {
			return err
		}
		for _, r := range result.Records {
			fmt.Println(cutoff.Format("15:04"), r.Value.Report.Scope, r.Value.Version, r.Value.Reference)
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
