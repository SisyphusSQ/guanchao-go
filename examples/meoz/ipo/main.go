// 默认只核对单券新股请求。不使用日内数据服务。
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
	venue := flag.String("venue", "XSHG", "股票场所 XSHG、XSHE 或 BJSE")
	symbol := flag.String("code", "688981", "六位股票代码，不能传申购代码")
	start := flag.String("start", "2020-07-01", "申购日闭区间起点")
	end := flag.String("end", "2020-07-10", "申购日闭区间终点")
	listed := flag.String("listed", "", "另限定所报上市日")
	online := flag.Bool("online", false, "已确认本人历史库新股产品、证券、个人服务器及预算")
	flag.Parse()
	q := meoz.NewShareQuery{
		ID:            model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.Venue(*venue), Code: *symbol},
		Subscriptions: model.DateRange{Start: model.Date(*start), End: model.Date(*end)}, ListedDay: model.Date(*listed),
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	var token gc.TokenSource
	if *online {
		token = gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("MEOZ_API_KEY")}, nil)
	}
	cfg := meoz.HistoryConfig{Token: token, Transport: tr, Products: []meoz.Product{meoz.NewShares}, Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}
	c, err := meoz.NewHistoryClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		return err
	}
	sel := gc.Selection{Source: meoz.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !*online {
		if err := gc.Check(c, meoz.NewShareEndpoint(), sel, q); err != nil {
			return err
		}
		fmt.Println("已核对单券申购日范围，未请求数据")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := gc.Query(ctx, c, meoz.NewShareEndpoint(), sel, q)
	var declared, paid, listing int
	for _, r := range out.Records {
		if r.Value.DeclarationDate != "" {
			declared++
		}
		if r.Value.PaymentDate != "" {
			paid++
		}
		if r.Value.ListedDate != "" {
			listing++
		}
	}
	fmt.Println("原报", len(out.Records), "有中签公布日", declared, "有缴款日", paid, "有上市日", listing, "覆盖", out.Completeness, "缺口", len(out.Failures))
	return err
}
