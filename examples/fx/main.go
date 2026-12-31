// 自编报价。每 100 单位的两侧买卖价分别为 4 和 5，反向每单位为 20 和 25。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const data = `[{
    "Key":{"Market":"CN","Channel":"desk","Kind":"spot",
           "Pair":{"Base":"JPY","Counter":"CNY"},"Date":"2025-04-08",
           "Zone":"Asia/Shanghai","ValueDate":"2025-04-10"},
    "Prices":{"Bid":"4.0000","Ask":"5.0000"},"Quantity":"100",
    "Observed":"2025-04-08T10:00:02+08:00",
    "Published":{"at":"2025-04-08T10:00:03+08:00"},
    "Version":"v1","Reference":"own-sample"
},{
    "Key":{"Market":"CN","Channel":"sample-fixing","Kind":"cny_fixing",
           "Pair":{"Base":"JPY","Counter":"CNY"},"Date":"2025-04-08",
           "Zone":"Asia/Shanghai"},
    "Prices":{"Rate":"4.3000"},"Quantity":"100",
    "Published":{"at":"2025-04-08T09:15:05+08:00"},
    "Version":"v1","Reference":"own-fixing"
}]`

func main() {
	server := flag.Bool("server", false, "按本人服务器定时用途查询合成资料，不启动任务")
	flag.Parse()
	env := guanchao.Local
	if *server {
		env = guanchao.Server | guanchao.Scheduled
	}
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	b, err := fx.Read("mine", strings.NewReader(data))
	if err != nil {
		log.Fatal(err)
	}
	if err := b.RegisterQuotesFor(client, env); err != nil {
		log.Fatal(err)
	}
	if err := b.RegisterFixingsFor(client, env); err != nil {
		log.Fatal(err)
	}
	q := fx.Query{
		Key: fx.Key{Market: "CN", Channel: "desk", Kind: fx.Spot, Pair: fx.Pair{Base: "JPY", Counter: "CNY"},
			Date: "2025-04-08", Zone: "Asia/Shanghai", ValueDate: "2025-04-10"},
		AsOf:    time.Date(2025, 4, 8, 2, 0, 3, 0, time.UTC),
		Display: &fx.Format{Pair: fx.Pair{Base: "CNY", Counter: "JPY"}, Quantity: model.DecimalFromInt(1), Scale: 4},
	}
	ctx := context.Background()
	sel := guanchao.Selection{Source: "mine", Method: model.MethodFile}
	result, err := guanchao.Query(ctx, client, fx.QuoteEndpoint(), sel, q)
	if err != nil {
		log.Fatal(err)
	}
	v := result.Records[0].Value
	raw, converted := v.Quote, v.Converted
	fmt.Println(raw.Quantity, raw.Key.Pair.Base, raw.Prices.Bid, raw.Prices.Ask, raw.Key.Pair.Counter)
	fmt.Println(converted.Format.Quantity, converted.Format.Pair.Base, converted.Prices.Bid, converted.Prices.Ask, converted.Format.Pair.Counter, converted.Origin)
	// 中间价有独立来源与发布时间，不从现汇两侧求平均或推断价值日。
	fixing := fx.Query{
		Key:  fx.Key{Market: "CN", Channel: "sample-fixing", Kind: fx.CNYFixing, Pair: q.Key.Pair, Date: q.Key.Date, Zone: q.Key.Zone},
		AsOf: q.AsOf,
	}
	report, err := guanchao.Query(ctx, client, fx.FixingEndpoint(), sel, fixing)
	if err != nil {
		log.Fatal(err)
	}
	quote := report.Records[0].Value.Quote
	fmt.Println("中间价", quote.Quantity, quote.Key.Pair.Base, quote.Prices.Rate, quote.Key.Pair.Counter)
}
