// 默认仅列出本次查询范围。-online 只供已核实本人账户产品与单次剩余额度的用户。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/lixinger"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func main() {
	online := flag.Bool("online", false, "已确认本人产品及单次额度，发出一次查询")
	server := flag.Bool("server", false, "运行于本人有权使用的个人服务器")
	forecast := flag.Bool("outlook", false, "只取最新预计解禁，不参与历史流通股计算")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := run(ctx, *online, *server, *forecast)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(ctx context.Context, online, server, forecast bool) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000925"}
	q := lixinger.Query{ID: id, Dates: model.DateRange{Start: "2025-02-10", End: "2025-02-12"}, Limit: 20}
	p := lixinger.EquityChanges
	if forecast {
		p = lixinger.UnlockOutlooks
	}
	if !online {
		fmt.Println("未联网", p, id.Code)
		if !forecast {
			fmt.Println(q.Dates, q.Limit)
		}
		return nil
	}
	env := guanchao.Local
	if server {
		env = guanchao.Server
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := lixinger.NewClient(lixinger.Config{
		Token:    guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("LIXINGER_TOKEN")}, nil),
		Products: []lixinger.Product{p}, Transport: tr,
		Windows: []guanchao.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}},
	}, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	s := guanchao.Selection{Source: lixinger.Source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	if forecast {
		r, err := guanchao.Query(ctx, c, lixinger.UnlockOutlookEndpoint(), s, id)
		fmt.Println("预计截面", r.Completeness, len(r.Records), len(r.Failures))
		return err
	}
	r, err := guanchao.Query(ctx, c, lixinger.EquityChangeEndpoint(), s, q)
	matches := 0
	for _, row := range r.Records {
		v := row.Value
		if v.Effective == "2025-02-11" && v.Total.Amount.Number != nil && v.Total.Amount.Number.Cmp(model.DecimalFromInt(678207158)) == 0 {
			matches++
		}
	}
	fmt.Println("股本变动", r.Completeness, len(r.Records), len(r.Failures), "生效日及公告总量匹配", matches)
	return err
}
