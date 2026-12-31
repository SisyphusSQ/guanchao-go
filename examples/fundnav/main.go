// 自编净值和分红，展示同类份额的年初以来收益和排行缺口。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func main() {
	ctx := context.Background()
	days := []model.Date{"2024-12-31", "2025-01-02", "2025-01-03"}
	published := func(day model.Date) model.Publication { return model.Publication{Day: day, Zone: "Asia/Shanghai"} }
	snapshot := fund.Snapshot{Market: "CN", Dates: model.DateRange{Start: days[0], End: days[2]}, Published: published("2024-12-30"), Complete: true}
	q := fund.RankQuery{Days: days, AsOf: time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC),
		Class: "A", Categories: []fund.Category{fund.Index}, Currency: "CNY", Period: fund.YearToDate, Method: fund.Reinvested}
	var rows []fund.NAVRecord
	for _, p := range []fund.ProductID{"甲", "乙", "丙", "丁"} {
		key := fund.ShareKey{Market: "CN", Product: p, Share: "A"}
		q.Samples = append(q.Samples, key)
		snapshot.Entries = append(snapshot.Entries, fund.Entry{
			Product: fund.Product{ID: p, Categories: q.Categories},
			Shares:  []fund.Share{{ID: key.Share, Class: q.Class, Currency: q.Currency}},
		})
		for i, day := range days {
			if p == "丁" && i == 1 {
				continue
			}
			unit := must(model.ParseDecimal([]string{"1.00", "1.00", "1.10"}[i]))
			dividend := fund.Distribution{PerShares: model.DecimalFromInt(10)}
			if p == "甲" {
				unit = must(model.ParseDecimal([]string{"1.00", "0.90", "0.99"}[i]))
				if i == 1 {
					dividend.Cash = model.DecimalFromInt(1)
				}
			}
			row := fund.NAVRecord{Key: key, Day: day, Published: published(day), Version: "example", Currency: q.Currency,
				Subscription: fund.Open, Redemption: fund.Open, Values: &fund.NetValues{Unit: &unit, Dividend: &dividend}}
			if p == "丙" && i == 2 {
				row.Redemption = fund.Suspended
			}
			rows = append(rows, row)
		}
	}
	directory := must(fund.NewDirectory("example-shares", []fund.Snapshot{snapshot}))
	n := must(fund.NewNAV("example-net-values", directory, rows))
	history := must(n.Lookup(ctx, fund.NAVQuery{Key: q.Samples[0], Days: q.Days, AsOf: q.AsOf}))
	for _, r := range history.Records {
		v := r.Value
		fmt.Println(v.Day, v.Key.Product, "单位净值", v.Values.Unit, "每十份分红", v.Values.Dividend.Cash)
	}
	result, err := n.Rank(ctx, q)
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	v := result.Records[0].Value
	fmt.Println(v.Criteria.Period, v.Criteria.Method, result.Completeness)
	for _, p := range v.Ranked {
		fmt.Println(p.Place, p.Key.Product, "收益比率", p.Ratio)
	}
	for _, p := range v.Excluded {
		fmt.Println("排除", p.Key.Product, p.On, string(p.Reason), "收益比率", p.Ratio)
	}
}
