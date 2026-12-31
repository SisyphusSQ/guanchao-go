// 默认离线。仅在本人账户许可和查询预算都已核实时启用 -online。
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
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moomoo"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "未完全核实", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	source := flag.String("source", moomoo.Source, "moomoo 最新成交或 ashareapi 机构版大单")
	online := flag.Bool("online", false, "本人已获权，允许按所选产品进行单次查询")
	server := flag.Bool("server", false, "已核准个人服务器运行")
	flag.Parse()
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := func(name string) gc.TokenSource {
		var key string
		if *online {
			key = os.Getenv(name)
		}
		return gc.NewTokenSource(gc.AccessToken{Value: key}, nil)
	}
	env := gc.Local
	if *server {
		env = gc.Server
	}
	id := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}
	s := gc.Selection{Source: *source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	switch *source {
	case moomoo.Source:
		cfg := moomoo.Config{Transport: tr, Token: token("MOOMOO_ACCESS_TOKEN"), Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}
		c, err := moomoo.NewTickerClient(cfg, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		q := moomoo.TickerQuery{ID: id, Currency: model.CurrencyCNY, Limit: 10}
		return read(*online, c, moomoo.TickerEndpoint(), s, q)
	case ashareapi.Source:
		cfg := ashareapi.AccountConfig{Transport: tr, Token: token("ASHAREAPI_KEY"), Products: []ashareapi.Product{ashareapi.LargeTrades}}
		c, err := ashareapi.NewAccountClient(cfg, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		q := ashareapi.LargeTradeQuery{ID: id, Currency: model.CurrencyCNY, MinimumCNY: 1000000, Limit: 10, MaxPages: 1}
		return read(*online, c, ashareapi.LargeTradeEndpoint(), s, q)
	default:
		return model.ErrInvalidRequest
	}
}

func read[Q, T any](online bool, c *gc.Client, ep *gc.Endpoint[Q, T], s gc.Selection, q Q) error {
	if !online {
		fmt.Println("仅离线检查成交请求", s.Source)
		return gc.Check(c, ep, s, q)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, ep, s, q)
	fmt.Println("来源", s.Source, "状态", r.Completeness, "原报", len(r.Records), "缺口", len(r.Failures))
	return err
}
