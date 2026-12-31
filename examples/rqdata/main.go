// 默认离线核实请求。只接受已有且在有效期内的本人令牌，不登录、不续签。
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
	rq "github.com/SisyphusSQ/guanchao-go/v2/ricequant"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	venue := flag.String("venue", "XSHE", "XSHE 或 XSHG")
	code := flag.String("code", "000004", "已核有效的单券代码")
	warnings := flag.Bool("warnings", false, "选择特别处理变更产品，未提供日期过滤，需要单券全历史查询权")
	start := flag.String("start", "2026-06-01", "变动日期起点")
	end := flag.String("end", "2026-07-31", "变动日期终点")
	online := flag.Bool("online", false, "已确认个人服务器、HTTP 产品、目标证券、次数和流量预算")
	flag.Parse()
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := rq.Config{Product: rq.StatusChanges, Transport: tr, Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}, MaxResponseBytes: 1 << 20}
	if *warnings {
		filter := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "start" || f.Name == "end" {
				filter = true
			}
		})
		if filter {
			return model.ErrInvalidRequest
		}
		cfg.Product = rq.WarningChanges
	}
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
	id := model.InstrumentID{Market: "CN", Asset: "stock", Venue: model.Venue(*venue), Code: *code}
	if *warnings {
		return read(c, rq.WarningEndpoint(), id, *online)
	}
	q := rq.StatusQuery{ID: id, Dates: model.DateRange{Start: model.Date(*start), End: model.Date(*end)}}
	return read(c, rq.StatusEndpoint(), q, *online)
}

func read[Q, T any](c *gc.Client, ep *gc.Endpoint[Q, T], q Q, online bool) error {
	sel := gc.Selection{Source: rq.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !online {
		if err := gc.Check(c, ep, sel, q); err != nil {
			return err
		}
		fmt.Println("仅检查产品与请求范围，未读取令牌或联网")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, ep, sel, q)
	fmt.Println("原报数", len(r.Records), "覆盖", r.Completeness, "缺口", len(r.Failures))
	return err
}
