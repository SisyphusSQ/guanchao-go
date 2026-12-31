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
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	product := flag.String("product", "funds", "选一个产品 funds、profile、etf 或 listing（TickFlow 匿名 ETF 标识）")
	online := flag.Bool("online", false, "确认本人非商业研究用途、权限及额度，允许单次查询")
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
	if product == "listing" {
		c, err := tickflow.NewETFDirectoryClient(tickflow.ETFDirectoryConfig{Transport: tr}, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		return read(ctx, c, tickflow.Source, etf.ReportedListingEndpoint(), etf.ListingRequest{Venue: model.VenueXSHG, Code: "510300"}, online)
	}
	token := func(name string) gc.TokenSource {
		key := ""
		if online {
			key = os.Getenv(name)
		}
		return gc.NewTokenSource(gc.AccessToken{Value: key}, nil)
	}
	limits := []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}
	if product == "etf" {
		c, err := qs.NewClient(qs.Config{Products: []qs.Product{qs.ETFs}, Token: token("QUANTSONAR_API_KEY"), Windows: limits, Transport: tr}, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		return read(ctx, c, qs.Source, qs.ETFEndpoint(), qs.ETFQuery{Venue: model.VenueXSHG, Code: "510300"}, online)
	}
	p := lx.Funds
	if product == "profile" {
		p = lx.FundProfiles
	} else if product != "funds" {
		return model.ErrInvalidRequest
	}
	c, err := lx.NewClient(lx.Config{Products: []lx.Product{p}, Token: token("LIXINGER_TOKEN"), Windows: limits, Transport: tr}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	codes := lx.FundCodes{"161725", "012414"}
	if p == lx.FundProfiles {
		return read(ctx, c, lx.Source, lx.FundProfileEndpoint(), codes, online)
	}
	return read(ctx, c, lx.Source, lx.FundEndpoint(), lx.FundQuery{Codes: codes}, online)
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
