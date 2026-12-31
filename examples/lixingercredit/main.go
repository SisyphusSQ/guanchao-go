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
	online := flag.Bool("online", false, "已确认本人产品及单次额度，发出一次查询")
	server := flag.Bool("server", false, "运行于本人有权使用的个人服务器")
	choice := flag.String("product", "money-supply", "money-supply、social-financing 或 rmb-loans，三选一")
	flag.Parse()
	if err := run(*online, *server, lx.Product(*choice)); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(online, server bool, product lx.Product) error {
	q := lx.MacroQuery{Dates: model.DateRange{Start: "2024-12-01", End: "2025-01-31"}, Limit: 4}
	var ep *gc.Endpoint[lx.MacroQuery, lx.ReportedCredit]
	switch product {
	case lx.MoneySupply:
		ep = lx.MoneySupplyEndpoint()
		q.Metrics = []string{"m.m1.t", "m.m1.t_y2y", "m.m2.t", "m.m2.c"}
	case lx.SocialFinancing:
		ep = lx.SocialFinancingEndpoint()
		q.Metrics = []string{"m.sf.t", "m.sf.c", "m.sf.t_y2y", "m.sf_rmbl.c"}
	case lx.RMBLoans:
		ep = lx.RMBLoansEndpoint()
		q.Metrics = []string{"m.rmb_l.t", "m.rmb_l.c", "m.rmb_h_l.c", "m.rmb_nfeg_l.c"}
	default:
		return model.ErrInvalidRequest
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
