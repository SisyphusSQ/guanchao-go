// 合成两个名称段和一个摘牌日。示例没有全市场名录，逐日均应保留部分覆盖。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func run(ctx context.Context) error {
	scope := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock}
	known := model.Publication{Day: "2024-02-20", Zone: "Asia/Shanghai"}
	first := model.DateRange{Start: "2024-02-01", End: "2024-02-05"}
	second := model.DateRange{Start: "2024-02-06", End: "2024-02-09"}
	end := model.DateRange{Start: "2024-02-10", End: "2024-02-10"}
	const id security.ID = "same-issue"
	entry := func(code string, dates model.DateRange) security.Entry {
		return security.Entry{ID: id, Dates: dates, Instrument: model.InstrumentID{
			Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: code,
		}}
	}
	batch := security.Snapshot{
		Scope: scope, Published: known, Dates: model.DateRange{Start: first.Start, End: end.End},
		Entries: []security.Entry{entry("000011", first), entry("000012", second)},
	}
	directory, err := security.NewDirectory("sample-identity", []security.Snapshot{batch}, scope)
	if err != nil {
		return err
	}
	timeline := security.Timeline{
		Scope: scope, ID: id,
		Listings: []security.Period[security.Listing]{
			{Key: "listed", Value: security.Listed, Dates: first, Published: known},
			{Key: "exit", Value: security.DelistingPeriod, Dates: second, Published: known},
			{Key: "removed", Value: security.Delisted, Dates: end, Published: known},
		},
		ShortNames: []security.Period[string]{
			{Key: "old", Value: "雨辰示例", Dates: first, Published: known},
			{Key: "new", Value: "雨辰示例退", Dates: second, Published: known},
		},
	}
	history, err := security.NewHistory("sample-events", []security.Timeline{timeline})
	if err != nil {
		return err
	}
	asOf := time.Date(2024, 2, 21, 0, 0, 0, 0, time.UTC)
	for _, day := range []model.Date{first.End, second.Start, end.Start} {
		result, err := history.StockPool(ctx, directory, scope, day, asOf)
		if err != nil && !errors.Is(err, model.ErrPartial) {
			return err
		}
		fmt.Printf("%s 覆盖=%s 缺口=%d\n", day, result.Completeness, len(result.Failures))
		for _, item := range result.Records {
			v := item.Value
			code := ""
			if v.Identity != nil {
				code = v.Identity.Instrument.Code
			}
			fmt.Printf("  稳定键=%s 当日代码=%q 简称=%q 上市范围=%s 依据=%s\n", v.ID, code, v.ShortName, v.Listed.Status, v.Listed.Reason)
		}
	}
	return nil
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
