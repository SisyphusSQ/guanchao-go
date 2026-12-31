// 由本人确认条款和剩余额度后才发出一次匿名 GET。仅打印计数及缺口。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	online := flag.Bool("personal-research", false, "已自行确认服务条款和本次匿名请求额度，限个人非商业用途")
	server := flag.Bool("server", false, "从本人服务器非交互调用")
	start := flag.String("start", "2026-12-23", "闭区间首日，上海 YYYY-MM-DD")
	end := flag.String("end", "2027-01-08", "闭区间末日，最多 30 日")
	flag.Parse()
	if !*online {
		flag.Usage()
		return
	}
	env := guanchao.Local
	if *server {
		env = guanchao.Server
	}
	if err := run(env, model.DateRange{Start: model.Date(*start), End: model.Date(*end)}); err != nil {
		fmt.Fprintln(os.Stderr, "未完整取得统一日历", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(env guanchao.Environment, dates model.DateRange) error {
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewClient(ashareapi.Config{
		Products: []ashareapi.Product{ashareapi.TradeCalendar}, Transport: tr,
	}, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sel := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := guanchao.Query(ctx, c, ashareapi.TradeCalendarEndpoint(), sel, dates)
	if r.Completeness != "" {
		opened := 0
		for _, row := range r.Records {
			if row.Value.Open {
				opened++
			}
		}
		fmt.Printf("状态 %s，已回日期 %d，标明开市 %d，取得时间 %v\n", r.Completeness, len(r.Records), opened, r.Meta.Collected)
		for _, f := range r.Failures {
			if d := f.Coverage.Dates; d != nil {
				fmt.Printf("%s %s 至 %s\n", f.Object, d.Start, d.End)
			}
		}
	}
	return err
}
