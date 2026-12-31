// 核对一只已确认的人民币 A 股，默认离线，不获取或打印行情。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/adjust"
)

func main() {
	study := flag.Bool("personal-research", false, "已确认个人研究资格、人民币证券及可用的两个签发名额")
	server := flag.Bool("server", false, "在本人服务器运行")
	flag.Parse()
	if !*study {
		fmt.Println("未联网。示例按 601398.SH 的 2024-07-15 至 17 日原价和累计因子快照试算。")
		return
	}
	env := guanchao.Local
	if *server {
		env = guanchao.Server
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := run(ctx, env); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, env guanchao.Environment) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "601398"}
	input := adjust.SnapshotQuery{ID: id, Expected: []model.Date{"2024-07-15", "2024-07-16", "2024-07-17"}}
	dates, err := input.Dates()
	if err != nil {
		return err
	}
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	config := moneytree.Config{Transport: transport, ConfirmedCNY: []model.InstrumentID{id}}
	dailyClient, err := moneytree.NewClient(config, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	factors, err := moneytree.NewFactorClient(config, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	selection := guanchao.Selection{Source: moneytree.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	daily, err := stock.QueryDaily(ctx, dailyClient, selection, stock.DailyRequest{ID: id, Dates: dates, Expected: input.Expected})
	if err != nil {
		return err
	}
	snapshot, err := guanchao.Query(ctx, factors, adjust.SnapshotEndpoint(), selection, input)
	if err != nil {
		return err
	}
	for _, direction := range []adjust.Direction{adjust.Forward, adjust.Backward} {
		q := adjust.Query{ID: id, Dates: dates, Scale: 6, Rounding: model.RoundHalfEven, Direction: direction}
		result, err := adjust.Preview(ctx, daily, q, adjust.Input{}, &snapshot)
		if err != nil {
			return err
		}
		fmt.Println("当前试算", result.Direction, result.Anchor, len(result.Result.Records), "行，首行状态", result.Result.Records[0].Value.Raw.Status)
	}
	return nil
}
