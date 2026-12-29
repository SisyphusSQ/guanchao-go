// 从两张自建 CSV 读取期货日表和一个合约的会员披露，不使用交易所文件或联网服务。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/derivative"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/table"
)

const daily = `交割月份,前结算,今开盘,最高价,最低价,收盘价,结算价,成交手,成交额,持仓手,持仓变化
2409,100,101,107,98,105,103,250,25.75,140,-3
`

const members = `类别,名次,会员代码,会员简称,数量,增减,披露数
成交,1,001,甲,90,3,
成交,2,007,乙,60,-2,
成交,明细合计,,,150,1,2
持买,1,007,乙,20,-1,1
`

func run() error {
	ctx := context.Background()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueSHFE, Asset: model.AssetFuture, Code: "demo2409"}
	key := derivative.Key{ID: id, Product: "demo", Month: "2024-09", Kind: derivative.Listed}
	start := model.Publication{Day: "2024-05-20", Zone: "Asia/Shanghai"}
	c := derivative.Contract{Key: key, Listed: "2024-05-22", LastTrading: "2024-09-13", Expiry: "2024-09-13", Published: start, Reference: "demo-listing"}
	r := derivative.Rule{Key: key, Published: start, Version: "v1", Reference: "demo-rule",
		Valid: model.DateRange{Start: c.Listed, End: c.LastTrading}, Multiplier: model.DecimalFromInt(10), MultiplierUnit: "吨/手",
		Tick: model.DecimalFromInt(1), PriceUnit: "元/吨", Currency: model.CurrencyCNY, OpenInterest: "单边", Settlement: "实物交割"}
	catalog, err := derivative.NewCatalog("my-specs", derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{r}})
	if err != nil {
		return err
	}

	day := derivative.FutureDay{Venue: id.Venue, Product: key.Product, Date: "2024-06-17"}
	report := derivative.FutureReport{FutureDay: day, Version: "daily-v1", Reference: "demo-daily",
		Published:   model.Publication{Day: day.Date, Zone: "Asia/Shanghai"},
		VolumeBasis: derivative.SingleSided, PositionBasis: derivative.SingleSided}
	opts := table.Options{Format: table.CSV}
	prices := derivative.FutureFile{FutureReport: report, Reader: strings.NewReader(daily), Options: opts, PriceUnit: r.PriceUnit}
	group := derivative.RankingScope{Level: derivative.ByContract, Code: id.Code, Month: key.Month, Group: "期货公司会员"}
	report.Version, report.Reference, report.VolumeBasis = "members-v1", "demo-members", derivative.DoubleSided
	ranks := derivative.FutureFile{FutureReport: report, Reader: strings.NewReader(members), Options: opts, Ranking: &group}
	b, err := derivative.ReadFutures(ctx, "my-futures", catalog, prices, ranks)
	if err != nil {
		return err
	}
	client := guanchao.NewClient()
	if err := b.RegisterDaily(client); err != nil {
		return err
	}
	if err := b.RegisterMembers(client); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "my-futures", Method: model.MethodFile}
	asOf := time.Date(2024, 6, 18, 1, 0, 0, 0, time.UTC)
	bars, err := guanchao.Query(ctx, client, derivative.FutureDailyEndpoint(), sel, derivative.DailyQuery{FutureDay: day, Code: id.Code, AsOf: asOf})
	if err != nil {
		return err
	}
	for _, row := range bars.Records {
		v := row.Value
		amount, err := v.Amount.Convert(model.UnitCurrency, nil)
		if err != nil {
			return err
		}
		fmt.Println(v.Spec.ID.Code, v.Date, "收盘", v.Close, "结算", v.Settlement, v.Spec.Rule.PriceUnit, "成交额", amount.Normalized.Number, "元")
	}
	lists, err := guanchao.Query(ctx, client, derivative.FutureMembersEndpoint(), sel, derivative.MembersQuery{FutureDay: day, Scope: group, AsOf: asOf})
	if err != nil && !errors.Is(err, model.ErrPartial) {
		return err
	}
	for _, item := range lists.Failures {
		if !errors.Is(item.Err, derivative.ErrRankingMissing) {
			return item.Err
		}
		fmt.Println("缺少排名", item.Object)
	}
	for _, row := range lists.Records {
		m := row.Value
		fmt.Println(m.Metric, "披露", len(m.Members), "名")
		if m.Total != nil {
			fmt.Println(m.Total.Scope, m.Total.Quantity.Number, "手")
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
