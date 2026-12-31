// 本例默认不联网。只输出时效和缺口，不展示行情原值。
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
	confirmed := flag.Bool("personal-research", false, "已自行接受 AShareAPI 条款，已核实样本和用途，按匿名个人非商业研究额度查询一次")
	scheduled := flag.Bool("scheduled", false, "在本人控制的个人服务器上非交互运行")
	flag.Parse()
	if !*confirmed {
		flag.Usage()
		return
	}
	env := guanchao.Local
	if *scheduled {
		env = guanchao.Server | guanchao.Scheduled
	}
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewClient(ashareapi.Config{Products: []ashareapi.Product{ashareapi.MainlandQuote},
		ConfirmedCNY: []model.InstrumentID{id}, Transport: tr}, guanchao.WithEnvironment(env))
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sel := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := guanchao.Query(ctx, c, stock.ReportedQuoteEndpoint(), sel, id)
	for _, rec := range r.Records {
		v := rec.Value
		fmt.Println("报价日期", v.Date, "收到", v.Received.String(), "交付", v.Delivery, "刷新间隔", v.RefreshInterval, "降级", v.Degraded)
		now := v.Received.Time()
		if age, e := v.AgeAt(now); e == nil {
			fmt.Println("收到时的报价年龄", age)
		} else {
			fmt.Println("报价年龄未知")
		}
		fmt.Println("按五分钟窗口判断", v.FreshnessAt(now, 5*time.Minute))
	}
	for _, f := range r.Failures {
		fmt.Println("缺口", f.Object, f.Err.Kind)
	}
	if err != nil && (!errors.Is(err, model.ErrPartial) || errors.Is(err, model.ErrUnauthorized) || errors.Is(err, model.ErrRateLimited) || errors.Is(err, model.ErrQuota)) {
		log.Fatal(err)
	}
}
