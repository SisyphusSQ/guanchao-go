// 默认只介绍合约和使用条件。持有人确认条款和月份后才可读取一次日表。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/taifex"
)

func number(v *model.Value) string {
	if v == nil {
		return "缺列或损坏"
	}
	if v.Number == nil {
		return string(v.Missing)
	}
	return v.Number.String()
}

func main() {
	online := flag.Bool("online", false, "联网读取一次开放日表")
	terms := flag.Bool("terms-confirmed", false, "本人已确认交易所网站条款及政府开放资料许可，保留署名")
	gold := flag.String("gold", "", "GDF 交割月份 YYYYMM")
	brent := flag.String("brent", "", "BRF 交割月份 YYYYMM")
	flag.Parse()
	if !*online {
		fmt.Println("未联网。请先阅读 docs/sources/taifex.md，指定 GDF 或 BRF 的交割月份和本人已确认的使用条件。")
		return
	}
	var q taifex.Query
	for _, item := range []struct {
		product taifex.Product
		month   string
	}{{taifex.Gold, *gold}, {taifex.Brent, *brent}} {
		if item.month == "" {
			continue
		}
		for _, s := range []taifex.Session{taifex.Regular, taifex.AfterHours} {
			q.Keys = append(q.Keys, taifex.Key{Product: item.product, Month: item.month, Session: s})
		}
	}
	c, err := taifex.NewClient(taifex.Config{TermsConfirmed: *terms, Transport: http.DefaultTransport},
		gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	sel := gc.Selection{Source: taifex.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := gc.Query(ctx, c, taifex.DailyEndpoint(), sel, q)
	if len(r.Records) > 0 {
		fmt.Println("金融監督管理委員會證券期貨局、臺灣期貨交易所，期貨每日交易行情（资料集 11319，年份见交易日期，未提供资料版次，摘取指定合约并转换日期格式）。")
		fmt.Println("https://data.gov.tw/dataset/11319 依政府資料開放授權條款第 1 版公開，使用者須遵守 https://data.gov.tw/license")
	}
	fmt.Println("完整性", r.Completeness, "采集", r.Meta.Collected)
	for _, rec := range r.Records {
		v := rec.Value
		fmt.Printf("%s %s %s %s %s 最后成交 %s 每日结算 %s 成交口数 %s 报价 %s/%s 每口 %d\n", v.Product, v.Month, v.Day, v.Zone, v.Session, number(v.Last), number(v.SettlementPrice), number(v.Volume), v.Currency, v.Per, v.Size)
	}
	for _, f := range r.Failures {
		fmt.Println("缺口", f.Object, f.Err)
	}
	if err != nil {
		log.Fatal(err)
	}
}
