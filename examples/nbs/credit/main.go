// 对照两年统计公报的货币、社会融资和信贷口径。默认只核请求，不联网。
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
	"github.com/SisyphusSQ/guanchao-go/v2/macro/credit"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs"
)

func run(ctx context.Context, online bool) error {
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := nbs.NewClient(nbs.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	selectSource := guanchao.Selection{Source: nbs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := nbs.AnnualCreditQuery{Latest: true}
	for _, year := range []int{2024, 2025} {
		for _, item := range []credit.Item{credit.M1, credit.M2, credit.SocialTotal, credit.RealEconomyRMB, credit.BankLoans} {
			q.Points = append(q.Points, nbs.AnnualPoint{Year: year, Item: item, Kind: credit.Stock})
			if item != credit.BankLoans {
				q.Points = append(q.Points, nbs.AnnualPoint{Year: year, Item: item, Kind: credit.StockYoY})
			}
			if item == credit.SocialTotal || item == credit.BankLoans {
				q.Points = append(q.Points, nbs.AnnualPoint{Year: year, Item: item, Kind: credit.Cumulative})
			}
		}
	}
	ep := nbs.AnnualCreditEndpoint()
	if err := guanchao.Check(c, ep, selectSource, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("用途和公报项目已核对，尚未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, selectSource, q)
	fmt.Printf("引自国家统计局网站 www.stats.gov.cn，金融统计由中国人民银行供数。采集=%v 状态=%s\n", r.Meta.Collected, r.Completeness)
	for _, row := range r.Records {
		v := row.Value
		src, to := v.Value.Source, v.Value.Normalized
		fmt.Printf("%s %s %s %s..%s 公报=%s %s %s %s %s %s → %s %s\n", v.Key.Item, v.Key.Kind, v.Key.Edition, v.Period.Start, v.Period.End, v.ID, v.Published.Day, v.Published.Zone, src.Currency, src.Number, src.Unit, to.Number, to.Unit)
	}
	for _, f := range r.Failures {
		fmt.Printf("缺口 %s %v %v\n", f.Object, f.Coverage.Dates, f.Err)
	}
	return err
}
func main() {
	online := flag.Bool("online", false, "已核本人研究用途及频率，在线订阅一次")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online); err != nil {
		log.Fatal(err)
	}
}
