// Source: the CNB。仅在显式指定 -online 后按公布日请求一次日表。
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
	"github.com/SisyphusSQ/guanchao-go/v2/cnb"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	date := flag.String("date", "2026-10-22", "布拉格公布日 YYYY-MM-DD")
	online := flag.Bool("online", false, "确认本人研究用途和发布节奏后，发送一次匿名请求")
	flag.Parse()
	if err := run(model.Date(*date), *online); err != nil {
		log.Fatal(err)
	}
}

func run(day model.Date, online bool) error {
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment}
	defer tr.CloseIdleConnections()
	c, err := cnb.NewClient(cnb.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: cnb.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	ep := cnb.ReferenceEndpoint()
	q := cnb.Query{Date: day, Bases: []model.Currency{"JPY", "CNY", "EUR", "HKD", "USD"}}
	if !online {
		if err := guanchao.Check(c, ep, sel, q); err != nil {
			return err
		}
		fmt.Println(cnb.Attribution, "已核对准入和参数，尚未联网")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	fmt.Println(cnb.Attribution, "采集", r.Meta.Collected, "状态", r.Completeness)
	for _, row := range r.Records {
		v := row.Value
		ref := v.Reference
		fmt.Printf("%s %s #%d  原报基准 %s %s  计价 %s  小数位 %d\n", v.Date, v.Zone, v.Issue, ref.Quantity, ref.Pair.Base, ref.Pair.Counter, ref.Rate.Scale())
		unit, problem := ref.Convert(fx.Format{Pair: ref.Pair, Quantity: model.DecimalFromInt(1), Scale: 6, Rounding: model.RoundHalfEven})
		if problem != nil {
			return problem
		}
		fmt.Println("使用者换算每单位", unit.Origin, "发生舍入", unit.Rounded)
	}
	for _, f := range r.Failures {
		fmt.Println("缺口", f.Object, f.Err)
	}
	return err
}
