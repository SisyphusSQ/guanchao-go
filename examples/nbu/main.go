// 显式传入 -online 时读取一次 NBU 记账价。默认只检查参数、用途和准入。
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
	"github.com/SisyphusSQ/guanchao-go/v2/nbu"
)

func run(ctx context.Context, online bool, dates []string) error {
	tr := new(http.Transport)
	defer tr.CloseIdleConnections()
	c, err := nbu.NewClient(nbu.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	if len(dates) == 0 {
		dates = []string{"2024-12-30", "2024-12-31", "2025-01-01", "2025-01-02"}
	}
	q := nbu.Query{Metals: []nbu.Metal{nbu.Gold, nbu.Silver, nbu.Platinum, nbu.Palladium}}
	for _, s := range dates {
		q.Dates = append(q.Dates, model.Date(s))
	}
	s := guanchao.Selection{Source: nbu.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	ep := nbu.ReferenceEndpoint()
	if err := guanchao.Check(c, ep, s, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("参数与准入已核对，尚未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, s, q)
	fmt.Println("National Bank of Ukraine https://bank.gov.ua/ 记账价 摘取并转换日期格式")
	fmt.Println("https://data.gov.ua/dataset/c0e4da17-2e98-4cfd-90c0-03f32a17189b  https://creativecommons.org/licenses/by/4.0/")
	fmt.Println("采集", r.Meta.Collected, "状态", r.Completeness)
	for _, item := range r.Records {
		v := item.Value
		fmt.Printf("%s %s 计算=%s 生效=%s %s %s %s/%s\n", v.Metal, v.Numeric, v.Calculated, v.Effective, v.Zone, v.Price.Number, v.Price.Currency, v.Per)
	}
	for _, f := range r.Failures {
		fmt.Println("缺口", f.Object, f.Coverage.Dates, f.Err)
	}
	return err
}

func main() {
	online := flag.Bool("online", false, "确认本人研究用途、署名和访问频率，联网读取一次")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online, flag.Args()); err != nil {
		log.Fatal(err)
	}
}
