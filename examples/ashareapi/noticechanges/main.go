// 默认只核对请求。-online 须提供前次已获准留存的 NoticeList，并确认本轮账户预算。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	as "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func run(ctx context.Context, online bool, path string, pages int) error {
	q := as.StockNoticeQuery{Stock: model.InstrumentID{
		Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000",
	}, Limit: 30, MaxPages: pages}
	var previous as.NoticeList
	var key string
	if online {
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &previous) != nil || previous.Validate() != nil ||
			previous.Query.Stock != q.Stock || previous.Query.Type != "" {
			return fmt.Errorf("未取得该证券上次完整目录及其请求")
		}
		key = os.Getenv("ASHAREAPI_KEY")
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := as.NewAccountClient(as.AccountConfig{
		Products: []as.Product{as.StockNotices}, Transport: tr,
		Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: key}, nil),
	}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	ep := as.StockNoticeEndpoint()
	sel := guanchao.Selection{Source: as.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if err := guanchao.Check(c, ep, sel, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("已核对单券目录请求，未读文件、Key 或联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	if err != nil {
		fmt.Printf("本轮目录状态=%s 缺口=%d，保留旧进度\n", r.Completeness, len(r.Failures))
		return err
	}
	changes, err := as.CompareNotices(previous, as.NoticeList{Query: q, Result: r})
	first := 0
	for _, row := range changes.Records {
		if row.Value.Previous == nil {
			first++
		}
	}
	fmt.Printf("目录新见=%d 同号变化=%d 缺口=%d\n", first, len(changes.Records)-first, len(changes.Failures))
	return err
}

func main() {
	online := flag.Bool("online", false, "本人已确认单券公告、留存、后台使用及翻页额度")
	prior := flag.String("previous", "", "同一账户前次获准留存的完整 NoticeList JSON 文件")
	pages := flag.Int("pages", 1, "本次最多请求几页，每页 30 条")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := run(ctx, *online, *prior, *pages); err != nil {
		log.Fatal(err)
	}
}
