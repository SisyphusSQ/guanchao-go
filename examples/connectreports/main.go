// 默认离线读取一条合成的自有档案。直连须确认本人权益并显式开启。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	g "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	product := flag.String("product", "archive", "archive、funds、north 或 south")
	start := flag.String("start", "2024-08-16", "起始交易日")
	end := flag.String("end", "2024-09-30", "结束交易日")
	code := flag.String("code", "", "场所内股票代码")
	venue := flag.String("venue", "", "XSHG、XSHE 或 XHKG")
	symbol := flag.String("symbol", "", "南向已核实原码")
	server := flag.Bool("server", false, "在本人已获权服务器运行")
	scheduled := flag.Bool("scheduled", false, "已获权的定时进程")
	online := flag.Bool("online", false, "确认已获所选产品和运行环境权限，发一次请求")
	flag.Parse()
	env := g.Local
	if *server {
		env = g.Server
	}
	if *scheduled {
		env |= g.Scheduled
	}
	if *product == "archive" && !*online {
		return archive(env)
	}
	p := map[string]qs.Product{"funds": qs.ConnectFunds, "north": qs.NorthboundHoldings, "south": qs.SouthboundHoldings}[*product]
	if p == "" || p == qs.ConnectFunds && (*code != "" || *venue != "" || *symbol != "") {
		return model.ErrInvalidRequest
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	cfg := qs.Config{Products: []qs.Product{p}, Transport: tr}
	if *online {
		cfg.Token = g.NewTokenSource(g.AccessToken{Value: os.Getenv("QUANTSONAR_TOKEN")}, nil)
	}
	c, err := qs.NewClient(cfg, g.WithEnvironment(env))
	if err != nil {
		return err
	}
	dates := model.DateRange{Start: model.Date(*start), End: model.Date(*end)}
	if p == qs.ConnectFunds {
		return observe(c, qs.ConnectFundsEndpoint(), dates, *online)
	}
	ep := qs.NorthboundHoldingsEndpoint()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.Venue(*venue), Asset: model.AssetStock, Code: *code}
	if p == qs.SouthboundHoldings {
		id.Market = "HK"
		ep = qs.SouthboundHoldingsEndpoint()
	}
	return observe(c, ep, qs.ConnectHoldingQuery{ID: id, Symbol: *symbol, Dates: dates}, *online)
}

func observe[Q, T any](c *g.Client, ep *g.Endpoint[Q, T], q Q, online bool) error {
	sel := g.Selection{Source: qs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !online {
		if err := g.Check(c, ep, sel, q); err != nil {
			return err
		}
		fmt.Println("本地注册和请求范围有效，尚未出站或确认账户权限")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, err := g.Query(ctx, c, ep, sel, q)
	fmt.Println("原报", r.Completeness, "记录", len(r.Records), "失败范围", len(r.Failures))
	return err
}

func archive(env g.Environment) error {
	const d model.Date = "2024-09-30"
	rule, err := flow.ShanghaiNorth.Disclosure(d)
	if err != nil {
		return err
	}
	fmt.Println("北向持有量披露频率", rule.HoldingFrequency, "下一季通道交易日序号", rule.HoldingTradingDay)
	sel := g.Selection{Source: "private-connect", Method: model.MethodCustom}
	shares, err := model.ParseValue("120", model.UnitShare, "")
	if err != nil {
		return err
	}
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "DEMO"}
	series := flow.ConnectSeries{Channel: rule.Channel, Field: flow.ConnectHolding, Kind: flow.Official, Frequency: flow.Quarterly, ID: &id}
	ev := flow.FlowEvidence{Publisher: "synthetic", Reference: "example", Version: "v1", Published: model.Publication{Day: "2024-10-30", Zone: rule.Zone}}
	s, err := flow.NewConnectSource(sel.Source, 1, flow.ConnectInput{ConnectSeries: series, Point: flow.FlowPoint{Date: d}, Evidence: ev, Value: &shares})
	if err != nil {
		return err
	}
	c := g.NewClient(g.WithEnvironment(env))
	if err = s.RegisterFor(c, env); err != nil {
		return err
	}
	req := flow.ConnectRequest{ConnectSeries: series, Dates: model.DateRange{Start: d, End: d}}
	r, err := flow.QueryConnect(context.Background(), c, sel, flow.ConnectQuery{ConnectRequest: req, AsOf: time.Date(2024, 10, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		return err
	}
	for _, row := range r.Result.Records {
		fmt.Println("合成持仓", row.Value.Raw.Point.Date, row.Value.Converted.Normalized.Number, "股")
	}
	return nil
}
