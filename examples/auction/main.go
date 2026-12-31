// 仅显式在线时读取本人已持有的专业版或以上账户。历史回放按条计费。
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
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "竞价未完全核实", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	mode := flag.String("mode", "stock", "stock 当日分时、stock-history 按条回放、volume 量额")
	day := flag.String("date", "", "仅回放需填上海交易日 YYYY-MM-DD")
	online := flag.Bool("online", false, "已获本人市场与产品权限并核过本次费用，允许单次查询")
	server := flag.Bool("server", false, "使用本人获准的服务器")
	flag.Parse()
	product := map[string]a.Product{"stock": a.OpeningAuction, "stock-history": a.OpeningHistory, "volume": a.OpeningVolume}[*mode]
	if product == "" {
		return model.ErrInvalidRequest
	}
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}
	plan, err := cn.Plan(id.Venue)
	if err != nil {
		return err
	}
	q := a.AuctionQuery{ID: id, Currency: model.CurrencyCNY, Plan: plan, Date: model.Date(*day), Mode: product}
	var key string
	if *online {
		key = os.Getenv("ASHAREAPI_KEY")
	}
	env := gc.Local
	if *server {
		env = gc.Server
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := a.NewAccountClient(a.AccountConfig{Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Transport: tr, Products: []a.Product{product}}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	s := gc.Selection{Source: a.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !*online {
		fmt.Println("离线核对开盘竞价", *mode)
		return gc.Check(c, a.AuctionEndpoint(), s, q)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, a.AuctionEndpoint(), s, q)
	fmt.Println("状态", r.Completeness, "缺口", len(r.Failures))
	for _, row := range r.Records {
		v := row.Value
		fmt.Println("日期有据", v.Date != "", "点数", len(v.Points), "已观察正撮合价", v.MatchObserved)
	}
	return err
}
