// 默认只核对请求。-online 会消耗本人已获权账户的单券公告额度。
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

func run(ctx context.Context, online bool, pages int) error {
	var key string
	if online {
		key = os.Getenv("ASHAREAPI_KEY")
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewAccountClient(ashareapi.AccountConfig{
		Products: []ashareapi.Product{ashareapi.StockNotices}, Transport: tr,
		Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: key}, nil),
	}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	ep := ashareapi.StockNoticeEndpoint()
	q := ashareapi.StockNoticeQuery{Stock: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}, Limit: 10, MaxPages: pages}
	sel := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if err := guanchao.Check(c, ep, sel, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("已核对沪市单券公告请求，未读取 Key，未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	fmt.Printf("目录状态=%s 条目=%d 缺口=%d\n", r.Completeness, len(r.Records), len(r.Failures))
	return err
}

func main() {
	online := flag.Bool("online", false, "本人已确认产品、用途、个人服务器和额度")
	pages := flag.Int("pages", 1, "最大请求页数")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online, *pages); err != nil {
		log.Fatal(err)
	}
}
