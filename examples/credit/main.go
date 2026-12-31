// 合成月报。分项只有“其中”列，不能当成完整分解。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/macro/credit"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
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
	server := flag.Bool("server", false, "按本人服务器定时用途查询合成资料，不启动任务")
	flag.Parse()
	env := guanchao.Local
	if *server {
		env = guanchao.Server | guanchao.Scheduled
	}
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	ctx := context.Background()
	first := sheet("v1", "2024-02-12", "10.50")
	second := sheet("v2", "2024-03-15", "10.49")
	second.Replaces = map[credit.Position]string{
		{Item: credit.SocialTotal, Kind: credit.Flow, End: month}:    "v1",
		{Item: credit.CorporateBonds, Kind: credit.Flow, End: month}: "v1",
	}
	money := credit.Sheet{
		Reader: strings.NewReader("期,M1余额\n一月,1.20\n"), Options: table.Options{Format: table.CSV},
		Region: "全国", Publisher: "示例", Edition: "A", Method: "示例范围",
		Archive: macro.Vintages, Version: "v1", Reference: "示例货币表", Published: first.Published,
		Layout: credit.Layout{Label: "期", Rows: map[string]credit.Axis{"一月": {End: month}},
			Columns: map[string]credit.Column{"M1余额": {Axis: credit.Axis{Item: credit.M1}, Kind: credit.Stock, Unit: model.UnitTrillion}}},
	}
	book, err := credit.Read(ctx, "credit-example", first, second, money)
	if err != nil {
		log.Fatal(err)
	}
	// 分别确认两张合成表都可使用。同一来源不会自动授予另一项权限。
	if err := book.RegisterCreditFor(client, env); err != nil {
		log.Fatal(err)
	}
	if err := book.RegisterMoneyFor(client, env); err != nil {
		log.Fatal(err)
	}
	selection := guanchao.Selection{Source: "credit-example", Method: model.MethodFile}
	q := credit.Query{Key: credit.Key{Region: "全国", Edition: "A", Item: credit.SocialTotal, Kind: credit.Flow},
		Ends: model.DateRange{Start: month, End: month}}
	for _, day := range []int{14, 16} {
		q.AsOf = time.Date(2024, time.March, day, 0, 0, 0, 0, time.UTC)
		r, err := guanchao.Query(ctx, client, credit.Endpoint(), selection, q)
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
	q.Item, q.Kind = credit.M1, credit.Stock
	m, err := guanchao.Query(ctx, client, credit.MoneyEndpoint(), selection, q)
	if err != nil {
		log.Fatal(err)
	}
	row := m.Records[0].Value.Selected
	fmt.Println("M1 余额", row.Original.Raw, "万亿元，合", row.Value.Number, "元")
}
