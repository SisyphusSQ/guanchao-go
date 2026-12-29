// 合成月报。分项只有“其中”列，不能当成完整分解。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/macro"
	"github.com/SisyphusSQ/guanchao-go/macro/credit"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/table"
)

const month model.Date = "2024-01-31"

func sheet(version string, day model.Date, amount string) credit.Sheet {
	col := func(i credit.Item) credit.Column {
		return credit.Column{Axis: credit.Axis{Item: i}, Kind: credit.Flow, Unit: model.UnitHundredMillion}
	}
	return credit.Sheet{Reader: strings.NewReader("期,合计,企业债\n一月," + amount + ",-0.25\n注,部分列示,\n"),
		Options: table.Options{Format: table.CSV}, Region: "全国", Publisher: "示例", Edition: "A", Method: "示例范围",
		Archive: macro.Vintages, Version: version, Reference: "示例月报-" + version,
		Published: model.Publication{Day: day, Zone: "Asia/Shanghai"},
		Layout: credit.Layout{Label: "期", Note: "部分列示", Rows: map[string]credit.Axis{"一月": {End: month}},
			Columns: map[string]credit.Column{"合计": col(credit.SocialTotal), "企业债": col(credit.CorporateBonds)}}}
}

func main() {
	ctx := context.Background()
	first := sheet("v1", "2024-02-12", "10.50")
	second := sheet("v2", "2024-03-15", "10.49")
	second.Replaces = map[credit.Position]string{
		{Item: credit.SocialTotal, Kind: credit.Flow, End: month}:    "v1",
		{Item: credit.CorporateBonds, Kind: credit.Flow, End: month}: "v1",
	}
	book, err := credit.Read(ctx, "credit-example", first, second)
	if err != nil {
		log.Fatal(err)
	}
	q := credit.Query{Key: credit.Key{Region: "全国", Edition: "A", Item: credit.SocialTotal, Kind: credit.Flow},
		Ends: model.DateRange{Start: month, End: month}}
	for _, day := range []int{14, 16} {
		q.AsOf = time.Date(2024, time.March, day, 0, 0, 0, 0, time.UTC)
		r, err := book.Lookup(ctx, q)
		if err != nil {
			log.Fatal(err)
		}
		row := r.Records[0].Value
		fmt.Printf("%s %s 亿元，合 %s 元，可见旧版 %d 条\n", row.Selected.Reference, row.Selected.Original.Raw, row.Selected.Value.Number, len(row.Earlier))
	}
	if _, err := book.Reconcile(ctx, q); errors.Is(err, credit.ErrIncomparable) {
		fmt.Println("没有完整分解依据，跳过加总")
	} else if err != nil {
		log.Fatal(err)
	}
}
