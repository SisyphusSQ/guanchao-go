// 示例只读自编的四行分笔，演示未提供源序号、合并口径和独立汇总时怎样使用源字段。
package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/tradecsv"
)

const input = `时间,成交价,手数,买卖盘性质
10:00:04,12.10,2,买盘
10:00:04,12.10,2,买盘
10:00:04,12.00,0,卖盘
10:00:05,12.00,,
`

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	o := tradecsv.DetailOptions{
		ID:  model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "DEMO"},
		Day: "2000-02-02", Version: "demo-session", Currency: model.CurrencyCNY,
	}
	file, err := tradecsv.ReadDetails(strings.NewReader(input), o)
	if err != nil {
		return err
	}
	// 文件在这里已可按原列、原行读取。需要按窗口查询时，再注册该来源。
	fmt.Println("文件列", file.Header)
	start := time.Date(2000, 2, 2, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
	w := stock.EventWindow{
		ID: o.ID, Day: o.Day, Version: o.Version,
		Times: model.TimeRange{Start: start, End: start.Add(time.Minute)},
	}
	series := stock.EventSeries{Window: w, Precision: model.PrecisionSecond, PageSize: 1}
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	src, err := stock.NewTradeDetailSource(sel.Source, series, file.Rows)
	if err != nil {
		return err
	}
	// 自编输入在个人服务器定时离线回放，不代表其他数据源也具备相同授权。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env), guanchao.WithPageLimit(4))
	if err := src.RegisterFor(c, env); err != nil {
		return err
	}
	out, err := stock.QueryTradeDetails(context.Background(), c, sel, w)
	if err != nil {
		return err
	}
	for _, row := range out.Result.Records {
		v := row.Value
		volume := "未提供"
		if v.Volume != nil && v.Volume.Number != nil {
			volume = v.Volume.Number.String()
		}
		fmt.Printf("%s 成交价 %s 手数 %s 性质 %q 方向 %s\n",
			v.Fields["时间"], v.Fields["成交价"], volume, v.RawDirection, v.Direction)
	}
	m := out.Missing
	fmt.Printf("共 %d 行，缺源序号 %d 行，粒度未知 %d 行，方向未知 %d 行，缺成交量 %d 行，缺成交额 %d 行\n",
		len(out.Result.Records), m.Sequence, m.Grain, m.Direction, m.Volume, m.Amount)
	fmt.Println("市场覆盖已验证", out.CoverageVerified, "独立汇总已核对", out.SummaryChecked)
	return nil
}
