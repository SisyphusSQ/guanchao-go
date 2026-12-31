// 默认打印产品和查询区间。只在 -online 模式读取相应账户的凭据。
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
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	online := flag.Bool("online", false, "本人已获本产品及运行环境权限，确认单次剩余额度")
	server := flag.Bool("server", false, "在本人有权使用的服务器运行")
	product := flag.String("product", "major", "major 大股东，executive 高管，pledge 质押，trade 重要股东")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := run(ctx, *online, *server, *product)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(ctx context.Context, online, server bool, product string) error {
	q := lx.Query{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600456"}, Dates: model.DateRange{Start: "2025-01-01", End: "2025-03-31"}, Limit: 30}
	env := gc.Local
	if server {
		env = gc.Server
	}
	p := map[string]lx.Product{"major": lx.MajorChanges, "executive": lx.ExecutiveChanges, "pledge": lx.SharePledges}[product]
	if p == "" && product != "trade" {
		return model.ErrInvalidRequest
	}
	if !online {
		fmt.Println("未联网", product, q.ID.Code, q.Dates)
		return nil
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	s := gc.Selection{Source: lx.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if product == "trade" {
		s.Source = qs.Source
		c, err := qs.NewClient(qs.Config{Products: []qs.Product{qs.HolderTrades}, Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil)}, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		r, err := gc.Query(ctx, c, qs.HolderTradeEndpoint(), s, qs.HolderTradeQuery{ID: q.ID, Dates: q.Dates})

		fmt.Println(product, r.Completeness, len(r.Records), len(r.Failures))
		return err
	}
	c, err := lx.NewClient(lx.Config{Products: []lx.Product{p}, Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("LIXINGER_TOKEN")}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	if p == lx.SharePledges {
		r, err := gc.Query(ctx, c, lx.SharePledgeEndpoint(), s, q)
		fmt.Println(product, r.Completeness, len(r.Records), len(r.Failures))
		return err
	}
	ep := lx.MajorChangeEndpoint()
	if p == lx.ExecutiveChanges {
		ep = lx.ExecutiveChangeEndpoint()
	}
	r, err := gc.Query(ctx, c, ep, s, q)
	fmt.Println(product, r.Completeness, len(r.Records), len(r.Failures))
	return err
}
