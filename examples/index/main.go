// 合成的单一来源。日线只有一个应有日，估值只有后一日快照，且缺 PB。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const file = `[{
 "Info":{
   "Key":{"Market":"CN","Compiler":"example","Code":"Q00987","Version":"rules-1","Kind":"total_return","Currency":"CNY"},
   "Name":"示例全收益","Scope":"跨场所股票，收盘发布",
   "Effective":{"Start":"2025-04-01","End":"2025-06-30"},
   "Aliases":["CN:XSHG:index:009987"],
   "Evidence":{"Version":"directory-1","Published":{"day":"2025-03-14","zone":"Asia/Shanghai"},"Collected":"2025-06-11T10:00:00+08:00"}
 },
 "Daily":{
   "Window":{"Dates":{"Start":"2025-06-09","End":"2025-06-10"}},
   "Statistics":"示例成分单边成交，不含场外",
   "Rows":[{
     "Day":"2025-06-09",
     "Evidence":{"Version":"quote-1","Published":{"at":"2025-06-09T16:00:00+08:00"},"Collected":"2025-06-11T10:00:00+08:00"},
     "Open":"1250.7","High":"1254.1","Low":"1242.0","Close":"1251.70",
     "Volume":{"number":"50200","unit":"share"},
     "Amount":{"number":"60.98","unit":"ten_thousand_currency","currency":"CNY"}
   }]
 },
 "Valuations":[{
    "Basis":{"Method":"aggregate-v1","Capital":"total"},
    "Window":{"Dates":{"Start":"2025-06-10","End":"2025-06-10"},"Snapshot":true},
    "Rows":[{
      "Day":"2025-06-10",
      "Evidence":{"Version":"valuation-1","Published":{"at":"2025-06-10T17:00:00+08:00"},"Collected":"2025-06-11T10:00:00+08:00"},
      "PETTM":"14.01","DividendYield":{"number":"2.300","unit":"percent"}
    }]
 }]
}]`

func main() {
	d, err := index.Read("demo-index", strings.NewReader(file))
	if err != nil {
		log.Fatal(err)
	}
	// 自编样本授予目录、日线和估值各自的离线使用权。
	const env = gc.Server | gc.Scheduled | gc.Offline
	c := gc.NewClient(gc.WithEnvironment(env))
	if err := d.RegisterDirectoryFor(c, env); err != nil {
		log.Fatal(err)
	}
	if err := d.RegisterDailyFor(c, env); err != nil {
		log.Fatal(err)
	}
	if err := d.RegisterValuationsFor(c, env); err != nil {
		log.Fatal(err)
	}
	sel := gc.Selection{Source: "demo-index", Method: model.MethodFile}
	ctx := context.Background()
	asOf := time.Date(2025, 6, 10, 12, 0, 0, 0, time.UTC)
	candidates, err := gc.Query(ctx, c, index.DirectoryEndpoint(), sel, index.Query{Market: "CN", Compiler: "example", Code: "Q00987", Day: "2025-06-10", AsOf: asOf})
	if err != nil {
		log.Fatal(err)
	}
	if len(candidates.Records) != 1 {
		log.Fatal("目录未唯一定位所需指数")
	}
	info := candidates.Records[0].Value
	fmt.Println(info.Key.Compiler, info.Key.Code, info.Key.Kind, info.Key.Currency, info.Key.Version)
	query := index.Request{Key: info.Key, Days: []model.Date{"2025-06-09", "2025-06-10"}, AsOf: asOf}
	bars, err := gc.Query(ctx, c, index.DailyEndpoint(), sel, query)
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	for _, record := range bars.Records {
		b := record.Value
		fmt.Println(b.Day, "收盘点位", b.Close, "成交量", b.Volume.Number, b.Volume.Unit, "成交额", b.Amount.Number, b.Amount.Unit, b.Amount.Currency)
	}
	for _, gap := range bars.Failures {
		fmt.Println(gap.Coverage.Dates.Start, gap.Object, "无日线")
	}
	estimates, err := gc.Query(ctx, c, index.ValuationEndpoint(), sel, index.ValuationRequest{Request: query, Basis: index.Basis{Method: "aggregate-v1", Capital: "total"}})
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	for _, record := range estimates.Records {
		v := record.Value
		fmt.Println(v.Day, v.Basis, "滚动市盈率", v.PETTM, "股息率", v.DividendYield.Number, v.DividendYield.Unit)
	}
	for _, gap := range estimates.Failures {
		if errors.Is(gap.Err, index.ErrSnapshotOnly) {
			fmt.Println(gap.Coverage.Dates.Start, "快照不覆盖该日")
			continue
		}
		fmt.Println(gap.Coverage.Dates.Start, "缺字段", gap.Object)
	}
}
