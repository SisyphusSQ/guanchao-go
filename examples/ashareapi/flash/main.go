// 默认只核对快讯请求。-online 需要本人已有付费产品和相应内容处理权。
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
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func run(ctx context.Context, online bool, q ashareapi.FlashQuery) error {
	var key string
	if online {
		key = os.Getenv("ASHAREAPI_KEY")
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewAccountClient(ashareapi.AccountConfig{
		Products: []ashareapi.Product{ashareapi.MarketFlash}, Transport: tr,
		Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: key}, nil),
	}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	ep := ashareapi.FlashEndpoint()
	sel := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if err := guanchao.Check(c, ep, sel, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("已核对市场快讯请求，未读取 Key，未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	fmt.Printf("窗口状态=%s 条目=%d 缺口=%d\n", r.Completeness, len(r.Records), len(r.Failures))
	if err != nil {
		return err
	}
	keys, err := ashareapi.FlashBoundary(r)
	if err != nil {
		return err
	}
	// 业务方确认已处理整批记录后，将 keys 整组与处理进度一起保存。
	fmt.Printf("候选同秒边界=%d，本例不写入进度\n", len(keys))
	return nil
}

func main() {
	online := flag.Bool("online", false, "本人已确认标准及以上快讯、第三方内容处理权、后台环境和额度")
	prior := flag.String("previous", "", "本产品上次已确认的 FlashKey 数组文件")
	var q ashareapi.FlashQuery
	flag.IntVar(&q.Limit, "limit", 10, "每页 1 到 200 条")
	flag.IntVar(&q.MaxPages, "pages", 1, "最多请求页数")
	flag.Parse()
	if *prior != "" {
		data, err := os.ReadFile(*prior)
		if err != nil || json.Unmarshal(data, &q.Previous) != nil || len(q.Previous) == 0 {
			log.Fatal("无法读取已确认的同秒边界")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online, q); err != nil {
		log.Fatal(err)
	}
}
