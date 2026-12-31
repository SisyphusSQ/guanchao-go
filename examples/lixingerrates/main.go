// 默认只显示请求。仅持有人核实产品、环境及额度后才可启用 -online。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	online := flag.Bool("online", false, "已确认本人产品、数据授权及单次额度，LPR 和 Shibor 另已核实基准数据渠道及使用许可，发出一次查询")
	server := flag.Bool("server", false, "运行于本人有权使用的个人服务器")
	treasury := flag.Bool("treasury", false, "改查大陆国债收益率")
	flag.Parse()
	if err := run(*online, *server, *treasury); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(online, server, treasury bool) error {
	product, ep := lx.InterestRates, lx.InterestRateEndpoint()
	q := lx.MacroQuery{Dates: model.DateRange{Start: "2025-01-20", End: "2025-01-21"}, Metrics: []string{"lpr_y1", "lpr_y5", "shibor_on", "shibor_m3"}, Limit: 5}
	if treasury {
		product, ep = lx.NationalDebt, lx.TreasuryYieldEndpoint()
		q.Metrics = []string{"tcm_m3", "tcm_y5", "tcm_y10", "tcm_y30"}
	}
	if !online {
		fmt.Println("未联网", product, q.Dates, q.Metrics)
		return nil
	}
	env := gc.Local
	if server {
		env = gc.Server
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := lx.NewClient(lx.Config{
		Token:    gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("LIXINGER_TOKEN")}, nil),
		Products: []lx.Product{product}, Transport: tr,
		Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}},
	}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, ep, gc.Selection{Source: lx.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}, q)
	fmt.Println(product, r.Completeness, "原报", len(r.Records), "缺口", len(r.Failures))
	return err
}
