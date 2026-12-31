// 只使用合成股票和行情。示例没有实时行情权限，也不会联网。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"reflect"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx := context.Background()
	first := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "DEMO-A"}
	second := first
	second.Code = "DEMO-B"
	missing := first
	missing.Venue, missing.Code = model.VenueBJSE, "DEMO-C"

	at, err := model.ParseInstant("2000-01-31T10:00:03+08:00")
	if err != nil {
		return err
	}
	collected, err := model.ParseInstant("2000-01-31T10:16:00+08:00")
	if err != nil {
		return err
	}
	w := stock.QuoteWindow{Day: "2000-01-31", Version: "sample-v1", AsOf: collected.Time(), FreshSince: collected.Time().Add(-time.Minute)}
	price, err := model.ParseValue("1250", model.UnitCent, model.CurrencyCNY)
	if err != nil {
		return err
	}
	limit, err := model.ParseValue("0", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}

	delay := 15 * time.Minute // 明示的来源延迟，不由采集时间减去报价时间计算。
	set := stock.QuoteSet{Venue: first.Venue, Rows: []stock.QuoteObservation{
		{QuoteInput: stock.QuoteInput{ID: first, Date: w.Day, Basis: stock.Unadjusted, At: &at,
			Fields: stock.QuoteFields[model.Value]{Last: &price, UpperLimit: &limit}},
			Precision: model.PrecisionSecond, Collected: &collected, Delay: &delay},
		{QuoteInput: stock.QuoteInput{ID: second, Date: w.Day, Basis: stock.Unadjusted, NoQuote: true}, Collected: &collected},
	}}
	sel := guanchao.Selection{Source: "my-quotes", Method: model.MethodCustom}
	source, err := stock.NewQuoteSource(sel.Source, w.Day, w.Version, 1, set)
	if err != nil {
		return err
	}
	// 自编输入在个人服务器定时离线回放，不代表其他数据源也具备相同授权。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env), guanchao.WithPageLimit(2)) // 合成名单每个场所最多读取两页。
	if err = source.RegisterFor(c, env); err != nil {
		return err
	}
	one, err := stock.QueryQuote(ctx, c, sel, first, w)
	if err != nil {
		return err
	}
	many, err := stock.QuerySnapshot(ctx, c, sel, stock.SnapshotRequest{QuoteWindow: w, IDs: []model.InstrumentID{first, second, missing}})
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnsupported) {
		return errors.New("应保留未覆盖的北交所请求和已返回的深市记录")
	}
	if !reflect.DeepEqual(one.Venues[0].Items[0], many.Venues[0].Items[0]) {
		return errors.New("同一版本单票和快照记录不一致")
	}
	for _, venue := range many.Venues {
		fmt.Println(venue.Venue, venue.Completeness, venue.Expected, venue.Quoted)
		for _, item := range venue.Items {
			fmt.Println(item.ID.Code, item.Status)
			if item.Status == stock.QuoteReported {
				v := item.Quote
				fmt.Println(v.At, v.Meta.Collected, v.Delivery, v.Freshness, v.Fields.Last.Normalized.Number)
				if v.Fields.UpperLimit != nil {
					fmt.Println("来源涨停价", v.Fields.UpperLimit.Normalized.Number, "缺少跌停价列", v.Fields.LowerLimit == nil)
				}
			}
		}
		for _, f := range venue.Failures {
			fmt.Println(f.Object, f.Err.Kind)
		}
	}
	return nil
}
