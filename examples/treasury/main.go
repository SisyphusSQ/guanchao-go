// 显式传入 -online 时按指定月份读取一份财政部收益率 XML。示例不保存原始资料。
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
	"github.com/SisyphusSQ/guanchao-go/v2/rate"
	"github.com/SisyphusSQ/guanchao-go/v2/treasury"
)

func run(ctx context.Context, online, real bool, dates []string) error {
	tr := new(http.Transport)
	defer tr.CloseIdleConnections()
	c, err := treasury.NewClient(treasury.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	s := guanchao.Selection{Source: treasury.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := treasury.Query{Tenors: []rate.Tenor{"1.5M", "10Y", "30Y"}}
	ep := treasury.NominalEndpoint()
	if real {
		q.Tenors = []rate.Tenor{"5Y", "10Y", "30Y"}
		ep = treasury.RealEndpoint()
	}
	if len(dates) == 0 {
		dates = []string{"2025-02-18", "2025-02-19"}
	}
	for _, d := range dates {
		q.Dates = append(q.Dates, model.Date(d))
	}
	if err := guanchao.Check(c, ep, s, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("已核对准入和请求，尚未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, s, q)
	fmt.Printf("U.S. Treasury 采集=%v 状态=%s\n", r.Meta.Collected, r.Completeness)
	for _, row := range r.Records {
		v := row.Value
		bp, problem := v.Yield.Convert(model.UnitBasisPoint, nil)
		if problem != nil {
			return problem
		}
		fmt.Printf("%s %s %s %s %s %s 原值=%s%% 水平=%s bp\n", v.Curve, v.Date, v.Zone, v.Tenor, v.Currency, v.Field, v.Raw, bp.Normalized.Number)
	}
	for _, f := range r.Failures {
		fmt.Println("缺口", f.Object, f.Coverage.Dates, f.Err)
	}
	return err
}

func main() {
	online := flag.Bool("online", false, "确认本人用途和访问频率，读取一次指定月的 XML")
	real := flag.Bool("real", false, "读取 TIPS 实际平价曲线")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online, *real, flag.Args()); err != nil {
		log.Fatal(err)
	}
}
