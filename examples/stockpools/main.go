// 默认只检查请求。显式确认个人研究权限后只发一笔目录或成员查询。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	research := flag.Bool("personal-research", false, "本人已确认研究权限和共享出口额度，发送一次请求")
	server := flag.Bool("server", false, "本人服务器定时使用")
	names := flag.String("pools", "", "逗号分隔的完整池 ID，留空只查目录")
	code := flag.String("id", "CN:XSHE:stock:000001", "仅在所选成员中反查的股票身份")
	flag.Parse()
	env := guanchao.Local
	if *server {
		env = guanchao.Server | guanchao.Scheduled
	}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	client, err := tickflow.NewStockPoolClient(security.StockListConfig{Transport: tr}, guanchao.WithEnvironment(env))
	if err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var id model.InstrumentID
	var ids []string
	if *names != "" {
		id, err = model.ParseInstrumentID(*code)
		if err != nil || id.Market != model.MarketCN || id.Asset != model.AssetStock {
			log.Fatal("请核对境内股票身份")
		}
		ids = strings.Split(*names, ",")
		err = guanchao.Check(client, tickflow.StockPoolMembersEndpoint(), sel, ids)
	} else {
		err = guanchao.Check(client, tickflow.StockPoolsEndpoint(), sel, struct{}{})
	}
	if err != nil {
		log.Fatal(err)
	}
	if !*research {
		fmt.Println("请求预检通过，未访问网络")
		return
	}
	var out model.Result[tickflow.StockPool]
	if ids == nil {
		out, err = guanchao.Query(ctx, client, tickflow.StockPoolsEndpoint(), sel, struct{}{})
	} else {
		out, err = guanchao.Query(ctx, client, tickflow.StockPoolMembersEndpoint(), sel, ids)
	}
	fmt.Printf("状态 %s，池数 %d，缺口 %d，采集 %v\n", out.Completeness, len(out.Records), len(out.Failures), out.Meta.Collected)
	if err != nil {
		log.Fatal(err)
	}
	if ids != nil {
		for _, r := range out.Records {
			fmt.Printf("池 %s，原报 %d，已读 %d，目标在本次列表 %t\n", r.Value.ID, r.Value.SymbolCount, len(r.Value.Members), slices.Contains(r.Value.Members, id))
		}
	}
}
