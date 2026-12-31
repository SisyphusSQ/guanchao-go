// 默认仅显示查询范围。-online 表示本人已核实产品许可、环境与单次预算。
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
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moomoo"
)

func main() {
	online := flag.Bool("online", false, "允许本人已获权的单次股票回购查询")
	server := flag.Bool("server", false, "已核准个人服务器运行")
	flag.Parse()
	q := moomoo.BuybackQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000925"}, Limit: 10}
	if !*online {
		fmt.Println("未联网", q.ID.Code, "每页上限", q.Limit, "仅首页")
		return
	}
	env := gc.Local
	if *server {
		env = gc.Server | gc.Scheduled
	}
	if err := run(q, env); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(q moomoo.BuybackQuery, env gc.Environment) error {
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := moomoo.Config{Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("MOOMOO_ACCESS_TOKEN")}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}
	c, err := moomoo.NewClient(cfg, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := gc.Selection{Source: moomoo.Source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	r, err := gc.Query(ctx, c, moomoo.BuybackEndpoint(), s, q)
	fmt.Println(r.Completeness, "原报", len(r.Records), "待核", len(r.Failures))
	return err
}
