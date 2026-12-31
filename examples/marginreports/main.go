// 仅在本人确认了对应产品、环境及本次请求额度时加 -online。默认只检查路由。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
	"github.com/SisyphusSQ/guanchao-go/v2/sparkdata"
)

func main() {
	product := flag.String("product", "quantsonar", "quantsonar 或 spark-detail 查沪市股票，spark-market 查沪市汇总")
	code := flag.String("market-code", "", "本人按产品字典核实的沪市代码，汇总查询必填")
	online := flag.Bool("online", false, "本人已核准本次调用")
	server := flag.Bool("server", false, "在已获准的本人服务器上运行")
	flag.Parse()
	if err := run(*product, *code, *online, *server); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(product, code string, online, server bool) error {
	env := gc.Local
	if server {
		env = gc.Server | gc.Scheduled
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := func(name string) gc.TokenSource {
		if !online {
			return gc.TokenSource{}
		}
		return gc.NewTokenSource(gc.AccessToken{Value: os.Getenv(name)}, nil)
	}
	options := gc.WithEnvironment(env)
	window := []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}
	sel := gc.Selection{Method: model.MethodOnline, Use: admission.PersonalResearch}
	var c *gc.Client
	var err error
	switch product {
	case "quantsonar":
		sel.Source = quantsonar.Source
		c, err = quantsonar.NewClient(quantsonar.Config{Products: []quantsonar.Product{quantsonar.Margins}, Transport: tr, Token: token("QUANTSONAR_API_KEY"), Windows: window}, options)
	case "spark-detail", "spark-market":
		sel.Source = sparkdata.Source
		open := sparkdata.NewMarginDetailClient
		if product == "spark-market" {
			open = sparkdata.NewMarginMarketClient
		}
		c, err = open(sparkdata.Config{Transport: tr, Token: token("SPARKDATA_API_KEY"), Windows: window}, options)
	default:
		return model.ErrInvalidRequest
	}
	if err != nil {
		return err
	}
	const day model.Date = "2025-09-19"
	if product == "spark-market" {
		return query(c, sel, sparkdata.MarginMarketEndpoint(), sparkdata.MarginMarketQuery{Day: day, Venue: model.VenueXSHG, MarketCode: code, ReportedName: "沪市"}, online)
	}
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}
	return query(c, sel, flow.ReportedMarginEndpoint(), flow.TradingDayQuery{ID: id, Day: day, ConfirmedCNY: true}, online)
}

func query[Q, T any](c *gc.Client, sel gc.Selection, ep *gc.Endpoint[Q, T], q Q, online bool) error {
	if !online {
		if err := gc.Check(c, ep, sel, q); err != nil {
			return err
		}
		fmt.Println("离线范围已核对", sel.Source)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, ep, sel, q)
	fmt.Println("状态", r.Completeness, "原报行数", len(r.Records), "缺口", len(r.Failures))
	return err
}
