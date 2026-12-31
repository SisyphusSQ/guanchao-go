// 仅供本人研究。显式传入 -online 时读取一次 ECB 参考价，打印原报及调用方派生的百单位折算。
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
	"github.com/SisyphusSQ/guanchao-go/v2/ecb"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func run(ctx context.Context, online bool, dates []string) error {
	tr := new(http.Transport)
	defer tr.CloseIdleConnections()
	client, err := ecb.NewClient(ecb.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	selection := guanchao.Selection{Source: ecb.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := ecb.Query{Latest: len(dates) == 0, Counters: []model.Currency{"USD", "CNY", "JPY"}}
	for _, s := range dates {
		q.Dates = append(q.Dates, model.Date(s))
	}
	ep := ecb.ReferenceEndpoint()
	if err := guanchao.Check(client, ep, selection, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("已核对准入和请求，尚未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, client, ep, selection, q)
	fmt.Printf("Source: ECB statistics 采集=%v 状态=%s\n", r.Meta.Collected, r.Completeness)
	for _, row := range r.Records {
		v := row.Value
		ref := v.Reference
		fmt.Printf("%s %s %s %s = %s %s\n", v.Date, v.Zone, ref.Quantity, ref.Pair.Base, ref.Rate, ref.Pair.Counter)
		hundred := fx.Format{Pair: fx.Pair{Base: ref.Pair.Counter, Counter: ref.Pair.Base}, Quantity: model.DecimalFromInt(100), Scale: 6, Rounding: model.RoundHalfEven}
		converted, problem := ref.Convert(hundred)
		if problem != nil {
			return problem
		}
		fmt.Printf("使用者换算 100 %s = %s EUR 舍入=%t\n", hundred.Pair.Base, converted.Prices.Rate, converted.Rounded)
	}
	for _, gap := range r.Failures {
		fmt.Println("缺口", gap.Object, gap.Coverage.Dates, gap.Err)
	}
	return err
}

func main() {
	online := flag.Bool("online", false, "已核对本人用途和访问频率，在线读取一次")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online, flag.Args()); err != nil {
		log.Fatal(err)
	}
}
