// 默认不联网。只报告时效与覆盖，实际调用前须核实样本、授权和同一出口的共享额度。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	confirmed := flag.Bool("personal-research", false, "已接受 AShareAPI 条款，确认样本和个人研究用途，最多两次匿名单券请求")
	scheduled := flag.Bool("scheduled", false, "在本人控制的个人服务器非交互运行")
	flag.Parse()
	if !*confirmed {
		flag.Usage()
		return
	}
	env := guanchao.Local
	if *scheduled {
		env = guanchao.Server | guanchao.Scheduled
	}
	sh := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Code: "600000", Asset: model.AssetStock}
	sz := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Code: "000001", Asset: model.AssetStock}
	bj := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Code: "920000", Asset: model.AssetStock}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewClient(ashareapi.Config{Transport: tr, Products: []ashareapi.Product{ashareapi.MainlandQuote}, ConfirmedCNY: []model.InstrumentID{sh, sz}}, guanchao.WithEnvironment(env))
	if err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r, err := stock.QueryReportedBatch(ctx, c, sel, []model.InstrumentID{sh, bj, sz, sh})
	fmt.Println("来源", r.Source, "完整性", r.Completeness, "分组", len(r.Chunks))
	for _, item := range r.Items {
		fmt.Println("输入位置", item.Positions, "场所", item.ID.Venue, "状态", item.Status, "跳过", item.Skipped, "缺口", item.Err)
		if v := item.Quote; v != nil {
			fmt.Println("日期", v.Date, "收到", v.Received.String(), "交付", v.Delivery, "时效", v.FreshnessAt(v.Received.Time(), 5*time.Minute))
		}
	}
	if err != nil && (!errors.Is(err, model.ErrPartial) || errors.Is(err, model.ErrUnauthorized) || errors.Is(err, model.ErrRateLimited) || errors.Is(err, model.ErrQuota) || ctx.Err() != nil) {
		log.Fatal(err)
	}
}
