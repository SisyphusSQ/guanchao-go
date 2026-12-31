// 合成示例。机构持仓更正不改变同一报告已公布的户数。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	server := flag.Bool("server", false, "用合成资料演示本人服务器定时读取权限，不联网或创建调度")
	flag.Parse()
	if err := run(*server); err != nil {
		log.Fatal(err)
	}
}

func run(server bool) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "DEMO"}
	pool := flow.SharePool{Class: "ordinary"}
	request := flow.HolderRequest{ID: id, Date: "2024-06-30", Table: flow.HolderCounts, Scope: flow.HolderScope{Shares: pool, Basis: pool, Method: "synthetic"}}
	capital, err := model.ParseValue("2", model.UnitTenThousandShares, "")
	if err != nil {
		return err
	}
	first, second := int64(100), int64(125)
	june := flow.HolderEdition{HolderRequest: request, Published: model.Publication{Day: "2024-08-20", Zone: "Asia/Shanghai"},
		Version: "original", Reference: "sample-h1", Count: &second, Capital: &capital}
	march := june
	march.Date, march.Published.Day, march.Reference, march.Count = "2024-03-31", "2024-04-25", "sample-q1", &first

	position := func(from flow.HolderEdition, n int64) flow.HolderEdition {
		from.Table, from.Count = flow.InstitutionHoldings, nil
		shares := model.DecimalFromInt(n)
		from.Positions = []flow.Holding{{Subject: equity.Holder{ID: "product-A", Name: "示例产品甲"},
			Shares: &model.Value{Number: &shares, Unit: model.UnitShare}}}
		return from
	}
	correction := position(june, 180)
	correction.Version, correction.Replaces, correction.Reference, correction.Published.Day = "revised", "original", "sample-fix", "2024-08-23"
	selection := guanchao.Selection{Source: "synthetic-holders", Method: model.MethodCustom}
	source, err := flow.NewHolderSource(selection.Source, 1, march, june, position(march, 200), position(june, 190), correction)
	if err != nil {
		return err
	}
	env := guanchao.Local
	if server {
		env = guanchao.Server | guanchao.Scheduled
	}
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := source.RegisterCountsFor(client, env); err != nil {
		return err
	}
	if err := source.RegisterPositionsFor(client, env); err != nil {
		return err
	}
	ctx := context.Background()
	q := flow.HolderQuery{HolderRequest: request, AsOf: time.Date(2024, 8, 24, 0, 0, 0, 0, time.UTC)}
	counts, err := flow.QueryHolderCounts(ctx, client, selection, q)
	if err != nil {
		return err
	}
	if counts.CountDelta != nil {
		fmt.Println("户数变化", *counts.CountDelta, "户，环比", counts.CountGrowth, "户均（股）", counts.Current.Average)
	}
	q.Table = flow.InstitutionHoldings
	for _, day := range []int{19, 21, 24} {
		q.AsOf = time.Date(2024, 8, day, 0, 0, 0, 0, time.UTC)
		report, err := flow.QueryHolderPositions(ctx, client, selection, q)
		if err != nil {
			return err
		}
		fmt.Println(q.AsOf.Format(time.DateOnly), report.Current.Status)
		for _, change := range report.Changes {
			if change.ShareDelta != nil {
				fmt.Println(report.Current.Selected.Value.Reference, "相对上季变化（股）", change.ShareDelta, "复算占比", change.After.CalculatedRatio)
			}
		}
	}
	return nil
}
