// 自编报价。每 100 单位的两侧买卖价分别为 4 和 5，反向每单位为 20 和 25。
package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/fx"
	"github.com/SisyphusSQ/guanchao-go/model"
)

const data = `[{
    "Key":{"Market":"CN","Channel":"desk","Kind":"spot",
           "Pair":{"Base":"JPY","Counter":"CNY"},"Date":"2025-04-08",
           "Zone":"Asia/Shanghai","ValueDate":"2025-04-10"},
    "Prices":{"Bid":"4.0000","Ask":"5.0000"},"Quantity":"100",
    "Observed":"2025-04-08T10:00:02+08:00",
    "Published":{"at":"2025-04-08T10:00:03+08:00"},
    "Version":"v1","Reference":"own-sample"
}]`

func main() {
	b, err := fx.Read("mine", strings.NewReader(data))
	if err != nil {
		log.Fatal(err)
	}
	c := guanchao.NewClient()
	if err := b.RegisterQuotes(c); err != nil {
		log.Fatal(err)
	}
	q := fx.Query{
		Key: fx.Key{Market: "CN", Channel: "desk", Kind: fx.Spot, Pair: fx.Pair{Base: "JPY", Counter: "CNY"},
			Date: "2025-04-08", Zone: "Asia/Shanghai", ValueDate: "2025-04-10"},
		AsOf:    time.Date(2025, 4, 8, 2, 0, 3, 0, time.UTC),
		Display: &fx.Format{Pair: fx.Pair{Base: "CNY", Counter: "JPY"}, Quantity: model.DecimalFromInt(1), Scale: 4},
	}
	result, err := guanchao.Query(context.Background(), c, fx.QuoteEndpoint(), guanchao.Selection{Source: "mine", Method: model.MethodFile}, q)
	if err != nil {
		log.Fatal(err)
	}
	v := result.Records[0].Value
	raw, converted := v.Quote, v.Converted
	fmt.Println(raw.Quantity, raw.Key.Pair.Base, raw.Prices.Bid, raw.Prices.Ask, raw.Key.Pair.Counter)
	fmt.Println(converted.Format.Quantity, converted.Format.Pair.Base, converted.Prices.Bid, converted.Prices.Ask, converted.Format.Pair.Counter, converted.Origin)
}
