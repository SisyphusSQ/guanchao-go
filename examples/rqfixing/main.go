// 默认离线检查米筐即期中间价请求。真实查询只读本人已核实授权的单一币对。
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
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	rq "github.com/SisyphusSQ/guanchao-go/v2/ricequant"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	base := flag.String("base", "JPY", "基准币，无数量前缀")
	counter := flag.String("counter", "CNY", "计价币")
	start := flag.String("start", "2025-01-02", "上海起始自然日")
	end := flag.String("end", "2025-01-03", "上海末自然日")
	online := flag.Bool("online", false, "本人已核实米筐 HTTP、基准及其来源许可、所选历史和个人后台用途，已预留次数及流量")
	flag.Parse()
	q := rq.FixingQuery{Pair: fx.Pair{Base: model.Currency(*base), Counter: model.Currency(*counter)}, Dates: model.DateRange{Start: model.Date(*start), End: model.Date(*end)}}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := rq.Config{Product: rq.CNYFixings, Transport: tr, Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}, MaxResponseBytes: 1 << 20}
	if *online {
		expires, err := time.Parse(time.RFC3339, os.Getenv("RQDATA_EXPIRES_AT"))
		if err != nil {
			return model.ErrUnauthorized
		}
		cfg.Token = gc.AccessToken{Value: os.Getenv("RQDATA_TOKEN"), ExpiresAt: expires}
	}
	c, err := rq.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		return err
	}
	sel := gc.Selection{Source: rq.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !*online {
		if err := gc.Check(c, rq.FixingEndpoint(), sel, q); err != nil {
			return err
		}
		fmt.Println("仅核中间价方向和日期，未读令牌或联网", q.Pair.Base, q.Pair.Counter, q.Dates.Start, q.Dates.End)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := gc.Query(ctx, c, rq.FixingEndpoint(), sel, q)
	fmt.Println("原报", len(out.Records), "覆盖", out.Completeness, "缺口", len(out.Failures))
	for _, row := range out.Records {
		v := row.Value
		fmt.Println(v.Key.Date, v.Key.Zone, v.Field, "原报基数", v.Quantity, v.Key.Pair.Base, "计价币", v.Key.Pair.Counter)
	}
	return err
}
