// 默认离线核对产品与范围。只在显式 -online 时读取本人已获权的密钥。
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
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	product := flag.String("product", "namechange", "已核准的 namechange、stockbasic、st 或 suspend")
	center := flag.String("center", "sz", "日内服务中心 sz 或 sh")
	venue := flag.String("venue", "XSHE", "证券场所 XSHG、XSHE 或 BJSE")
	symbol := flag.String("code", "002711", "已核实的六位代码")
	start := flag.String("start", "2015-08-01", "公告日起点")
	end := flag.String("end", "2015-08-31", "公告日终点")
	status := flag.String("status", "", "stockbasic 的状态 L、P 或 D")
	day := flag.String("day", "", "已核证券身份对应的交易日")
	original := flag.Bool("original920", false, "北市已独立确认原生 920")
	online := flag.Bool("online", false, "确认本人获权在个人服务器使用所选产品、中心和单次额度")
	flag.Parse()
	var key gc.TokenSource
	if *online {
		key = gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("MEOZ_API_KEY")}, nil)
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	p := meoz.Product(*product)
	c, err := meoz.NewIntradayClient(meoz.IntradayConfig{Token: key, Transport: tr, Center: meoz.IntradayCenter(*center), Products: []meoz.Product{p}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		return err
	}
	id := model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.Venue(*venue), Code: *symbol}
	switch p {
	case meoz.STFlags, meoz.Suspensions:
		q := meoz.StockDayQuery{ID: id, Day: model.Date(*day), Original920: *original}
		if p == meoz.Suspensions {
			return read(c, meoz.SuspensionEndpoint(), q, *online)
		}
		return read(c, meoz.STEndpoint(), q, *online)
	case meoz.NameChanges:
		q := meoz.NameChangeQuery{ID: id, Announcements: model.DateRange{Start: model.Date(*start), End: model.Date(*end)}}
		return read(c, meoz.NameChangeEndpoint(), q, *online)
	case meoz.StockBasics:
		return read(c, meoz.ListingEndpoint(), meoz.ListingQuery{ID: id, Status: *status}, *online)
	}
	return model.ErrUnsupported
}

func read[Q, T any](c *gc.Client, ep *gc.Endpoint[Q, T], q Q, online bool) error {
	sel := gc.Selection{Source: meoz.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !online {
		if err := gc.Check(c, ep, sel, q); err != nil {
			return err
		}
		fmt.Println("已核对请求配置，未读取密钥或访问服务")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := gc.Query(ctx, c, ep, sel, q)
	fmt.Println("原报", len(out.Records), "覆盖", out.Completeness, "缺口", len(out.Failures))
	return err
}
