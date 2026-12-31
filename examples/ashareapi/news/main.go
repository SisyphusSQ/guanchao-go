// 默认只在本地核对产品和参数。-online 会用调用方自备的本人 Key 发起计费请求。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func run(ctx context.Context, online bool) error {
	var key string
	if online {
		key = os.Getenv("ASHAREAPI_KEY")
	}
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	cfg := ashareapi.AccountConfig{
		Token:     guanchao.NewTokenSource(guanchao.AccessToken{Value: key}, nil),
		Transport: transport, Products: []ashareapi.Product{ashareapi.StockNews},
	}
	c, err := ashareapi.NewAccountClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	ep := ashareapi.StockNewsEndpoint()
	sel := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := ashareapi.StockNewsQuery{Stocks: []model.InstrumentID{
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"},
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"},
	}, Limit: 10}
	if err := guanchao.Check(c, ep, sel, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("已核对个股新闻列表的用途和参数。未读取 Key，未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	fmt.Printf("个股新闻 状态=%s 命中=%d 缺口=%d\n", r.Completeness, len(r.Records), len(r.Failures))
	// 本例只保留汇总。ID 相同可对照 Requested，Echoed 为假时没有行内的证券关联证据。
	counts := map[string]int{}
	echoed := 0
	for _, row := range r.Records {
		counts[row.Value.ID]++
		if row.Value.Echoed {
			echoed++
		}
	}
	fmt.Printf("原始编号数=%d 行内回显数=%d\n", len(counts), echoed)
	for _, f := range r.Failures {
		fmt.Printf("范围=%v 位置=%s 类型=%s\n", f.Instrument, f.Object, f.Err.Kind)
	}
	return err
}

func main() {
	online := flag.Bool("online", false, "已核实本人账号、服务器与资讯列表权限，允许两次计费请求")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online); err != nil {
		log.Fatal(err)
	}
}
