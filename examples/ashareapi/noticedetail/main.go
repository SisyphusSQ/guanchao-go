// 默认只在本机核对参数。-online 仅供本人有权读取指定公告时使用。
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

func run(ctx context.Context, online bool, expected int64) error {
	// 真实使用可直接从已获权目录选中条目，调用 item.DetailQuery()。
	item := ashareapi.NoticeItem{Stock: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}, ID: "nos1001"}
	var key string
	if online {
		id, err := model.ParseInstrumentID(os.Getenv("ASHAREAPI_NOTICE_STOCK"))
		if err != nil {
			return model.ErrInvalidRequest
		}
		item.Stock = id
		item.ID = os.Getenv("ASHAREAPI_NOTICE_ID")
		item.RawUpdateTime = os.Getenv("ASHAREAPI_NOTICE_UPDATE")
		key = os.Getenv("ASHAREAPI_KEY")
	}
	q := item.DetailQuery()
	q.ExpectedBytes = expected
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewAccountClient(ashareapi.AccountConfig{Products: []ashareapi.Product{ashareapi.NoticeDetails},
		Transport: tr, Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: key}, nil)},
		guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	ep := ashareapi.NoticeDetailEndpoint()
	sel := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if err := guanchao.Check(c, ep, sel, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("已核对公告详情请求，未读取环境变量，未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	if err != nil && r.Completeness == "" {
		return err
	}
	fmt.Printf("状态=%s 缺口=%d\n", r.Completeness, len(r.Failures))
	for _, record := range r.Records {
		text, readErr := record.Value.Text()
		fmt.Printf("正文可读=%t 字节数=%d 带链接=%t\n", readErr == nil, len(text), record.Value.HasLink)
	}
	return err
}

func main() {
	online := flag.Bool("online", false, "本人已核实账号、公告阅读和个人服务器权限及额度")
	expected := flag.Int64("bytes", 0, "已核实 UTF-8 纯文字节数，0 表示未知")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := run(ctx, *online, *expected); err != nil {
		log.Fatal(err)
	}
}
