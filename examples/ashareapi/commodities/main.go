// 单品种日线示例。默认离线检查，显式联网时只访问一次，输出保留已知缺口。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func run(ctx context.Context, online bool, series ashareapi.CommoditySeries) error {
	tr := new(http.Transport)
	defer tr.CloseIdleConnections()
	c, e := ashareapi.NewClient(ashareapi.Config{Transport: tr, Products: []ashareapi.Product{ashareapi.CommodityBar}}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if e != nil {
		return e
	}
	ep := ashareapi.CommodityEndpoint()
	s := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if e := guanchao.Check(c, ep, s, series); e != nil {
		return e
	}
	if !online {
		fmt.Println("已核对单品种参数及准入，尚未联网")
		return nil
	}
	r, e := guanchao.Query(ctx, c, ep, s, series)
	fmt.Println(series, r.Meta, "采集", r.Meta.Collected, "状态", r.Completeness)
	if len(r.Records) > 0 {
		v := r.Records[0].Value
		fmt.Println("上游", v.Upstream, "仅按代码关联", !v.Echoed, "降级", v.Degraded, "服务标旧", v.ServiceStale)
		fmt.Println("最近原报", v.Date, "last", v.Last, "成交量", v.Volume, "持仓量", v.OpenInterest)
		fmt.Println("标准合约参考资料", v.Reference, "来源单位或缩放未确认，不能直接换算")
	}
	for _, f := range r.Failures {
		fmt.Println("未确认", f.Object, f.Coverage.Dates, f.Err)
	}
	return e
}

func main() {
	online := flag.Bool("online", false, "已接受相关条款，确认个人研究用途和额度后单次读取")
	series := flag.String("series", "fuCL", "来源代码 fuCL、fuGC 或 fuHG")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if e := run(ctx, *online, ashareapi.CommoditySeries(*series)); e != nil {
		log.Fatal(e)
	}
}
