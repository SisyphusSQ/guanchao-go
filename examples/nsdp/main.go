// 默认只检查访问用途，不取数。明确授权的本人研究仅一次读取国家主要数据页。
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
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs/nsdp"
)

func main() {
	online := flag.Bool("personal-research", false, "已确认本人非商业用途、同站间隔和访问条件，在线读取一次")
	scheduled := flag.Bool("scheduled", false, "声明在本人控制的服务器定时任务中运行")
	flag.Parse()
	env := guanchao.Local
	if *scheduled {
		env = guanchao.Server | guanchao.Scheduled
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	client, err := nsdp.NewClient(nsdp.Config{Transport: tr}, guanchao.WithEnvironment(env))
	if err != nil {
		log.Fatal(err)
	}
	q := nsdp.Query{Series: []nsdp.Series{
		nsdp.M1, nsdp.M2, nsdp.DomesticCredit, nsdp.NetClaimsOnGeneralGovernment,
		nsdp.ClaimsOnNonFinancialSectors, nsdp.ClaimsOnOtherFinancialSectors,
		nsdp.GDPQuarterCurrent, nsdp.GDPQuarterConstant2025, nsdp.GDPQuarterIndex,
		nsdp.CPIBase2025, nsdp.PPIBase2025,
	}}
	route := guanchao.Selection{Source: nsdp.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if err := guanchao.Check(client, nsdp.Endpoint(), route, q); err != nil {
		log.Fatal(err)
	}
	if !*online {
		fmt.Println("仅核对主表查询和用途，未联网")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := guanchao.Query(ctx, client, nsdp.Endpoint(), route, q)
	fmt.Printf("引自国家统计局网站 www.stats.gov.cn，NSDP，采集=%v 返回=%s 有效=%d 缺口=%d\n", r.Meta.Collected, r.Completeness, len(r.Records), len(r.Failures))
	for _, row := range r.Records {
		v := row.Value
		fmt.Printf("%s 期末=%s 前期推算=%t 更新日=%s 原单位=%s 换算单位=%s\n", v.Series, v.Period.End, v.Previous, v.PageUpdated, v.Value.Source.Unit, v.Value.Normalized.Unit)
	}
	for _, f := range r.Failures {
		fmt.Printf("未核 %s %v\n", f.Object, f.Err)
	}
	if err != nil {
		log.Fatal(err)
	}
}
