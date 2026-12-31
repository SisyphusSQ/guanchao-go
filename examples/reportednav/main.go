// 默认只核对注册和请求。指定 -online 时仅向一个已获准的产品发起一次请求。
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
	product := flag.String("product", "unit", "选择产品 unit、cumulative 或 etf")
	online := flag.Bool("online", false, "已确认本人权限及额度，允许单次查询")
	server := flag.Bool("server", false, "运行于本人有权使用的个人服务器")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := run(ctx, *product, *online, *server)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(ctx context.Context, product string, online, server bool) error {
	env := gc.Local
	if server {
		env = gc.Server
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := func(name string) gc.TokenSource {
		key := ""
		if online {
			key = os.Getenv(name)
		}
		return gc.NewTokenSource(gc.AccessToken{Value: key}, nil)
	}
	limits := []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}
	if product == "etf" {
		c, err := qs.NewClient(qs.Config{Products: []qs.Product{qs.ETFNetValues}, Token: token("QUANTSONAR_API_KEY"), Windows: limits, Transport: tr}, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		return read(ctx, c, qs.Source, qs.ETFNAVEndpoint(), qs.ETFDailyQuery{ID: model.InstrumentID{Market: "CN", Asset: model.AssetETF, Venue: model.VenueXSHG, Code: "510300"}, Currency: "CNY", Days: []model.Date{"2025-12-30", "2025-12-31"}}, online)
	}
	p := lx.FundNetValues
	if product == "cumulative" {
		p = lx.FundTotalNetValues
	} else if product != "unit" {
		return model.ErrInvalidRequest
	}
	c, err := lx.NewClient(lx.Config{Products: []lx.Product{p}, Token: token("LIXINGER_TOKEN"), Windows: limits, Transport: tr}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	q := lx.FundDailyQuery{Code: "161725", Currency: "CNY", Days: []model.Date{"2021-12-24", "2021-12-31"}, Limit: 10}
	if p == lx.FundTotalNetValues {
		return read(ctx, c, lx.Source, lx.FundTotalNetValueEndpoint(), q, online)
	}
	return read(ctx, c, lx.Source, lx.FundNetValueEndpoint(), q, online)
}

func read[Q, T any](ctx context.Context, c *gc.Client, source string, ep *gc.Endpoint[Q, T], q Q, online bool) error {
	selection := gc.Selection{Source: source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	if !online {
		if err := gc.Check(c, ep, selection, q); err != nil {
			return err
		}
		fmt.Println("未联网，已核对产品及参数", source)
		return nil
	}
	r, err := gc.Query(ctx, c, ep, selection, q)
	if len(r.Records)+len(r.Failures) > 0 {
		fmt.Println(source, r.Completeness, len(r.Records), len(r.Failures))
	}
	return err
}
