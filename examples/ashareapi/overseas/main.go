// 单标的读取示例。默认离线核对，不自动选择市场日历。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func run(ctx context.Context, online bool, symbol, path string) error {
	tr := new(http.Transport)
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewClient(ashareapi.Config{Transport: tr, Products: []ashareapi.Product{ashareapi.OverseasQuote}}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	ep := ashareapi.OverseasEndpoint()
	s := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := ashareapi.OverseasSymbol(symbol)
	if err := guanchao.Check(c, ep, s, q); err != nil {
		return err
	}
	var cal *calendar.Calendar
	if path != "" {
		var f struct {
			Info calendar.Info
			Days []calendar.Day
		}
		b, e := os.ReadFile(path)
		if e != nil || json.Unmarshal(b, &f) != nil {
			return errors.New("无法读取自备日历")
		}
		cal, err = calendar.New(f.Info, f.Days)
		if err != nil {
			return err
		}
	}
	if !online {
		fmt.Println("已核对参数及准入，尚未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, s, q)
	if len(r.Records) == 0 {
		return err
	}
	p := r.Records[0].Value
	fmt.Printf("来源 %s 上游 %s 采集 %s 状态 %s 行数 %d 代码回显 %t\n", r.Meta, p.Upstream, p.Received, r.Completeness, len(r.Records), p.Echoed)
	fmt.Printf("日期级延迟报价 刷新周期 %s 服务缓存标旧 %t 服务年龄 %v 降级 %t 原因 %s\n", p.RefreshInterval, p.ServiceStale, p.ServiceAge, p.Degraded, p.Reason)
	for _, f := range r.Failures {
		fmt.Println("缺口", f.Object, f.Coverage.Dates, f.Err)
	}
	printPrice("最近原报", p)
	if cal == nil {
		return err
	}
	cutoff := time.Now()
	aligned, e := ashareapi.LatestRegular(r, cal, cutoff)
	if aligned.Expected != "" {
		sh, _ := time.LoadLocation("Asia/Shanghai")
		fmt.Println("上海截止", cutoff.In(sh), "最近已结束常规日", aligned.Expected, "日历结束边界", aligned.End.In(sh))
	}
	if aligned.Price != nil {
		printPrice("已结束常规日对应原报", *aligned.Price)
	}
	return e
}

func printPrice(label string, p ashareapi.OverseasPrice) {
	fmt.Println(label, p.Symbol, p.Market, p.Asset, p.Zone, p.Date, p.Last.Number, p.Last.Unit, p.Last.Currency)
}

func main() {
	online := flag.Bool("online", false, "已接受相关条款，确认个人用途和额度后发出一个匿名请求")
	symbol := flag.String("symbol", "hk00700", "本产品已核的来源单票代码")
	path := flag.String("calendar", "", "与该标的匹配的已获权日历 JSON")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := run(ctx, *online, *symbol, *path); err != nil {
		log.Fatal(err)
	}
}
