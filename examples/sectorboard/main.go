// 默认只检查板块榜配置并演示合成日线复算。-online 会请求一次付费整表。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "未完全核实", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	online := flag.Bool("online", false, "本人已获整表权限，已确认按响应体积计费和额度，发送一次请求")
	server := flag.Bool("server", false, "本人服务器环境")
	codes := flag.String("check", "", "逗号分隔的本地对账代码，不会缩小整表")
	flag.Parse()
	env := gc.Local
	if *server {
		env = gc.Server
	}
	var key string
	if *online {
		key = os.Getenv("ASHAREAPI_KEY")
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewAccountClient(ashareapi.AccountConfig{
		Token:    gc.NewTokenSource(gc.AccessToken{Value: key}, nil),
		Products: []ashareapi.Product{ashareapi.SectorBoard}, Transport: tr,
	}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	sel := gc.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := ashareapi.SectorBoardQuery{}
	if *codes != "" {
		q.CheckCodes = strings.Split(*codes, ",")
	}
	if !*online {
		if err := gc.Check(c, ashareapi.SectorBoardEndpoint(), sel, q); err != nil {
			return err
		}
		fmt.Println("仅检查配置，未联网")
		return sample()
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, e := gc.Query(ctx, c, ashareapi.SectorBoardEndpoint(), sel, q)
	changes, conflicts := 0, 0
	for _, row := range r.Records {
		if row.Value.ChangePercent != nil {
			changes++
		}
		if row.Value.Conflict {
			conflicts++
		}
	}
	fmt.Println("实收原报", len(r.Records), "有涨幅", changes, "同码多行", conflicts, "采集", r.Meta.Collected, "状态", r.Completeness, "缺口", len(r.Failures))
	return e
}

func sample() error {
	// 合成证据只为说明参数。真实响应缺少业务日、版本和收盘依据时，不应调用复算。
	stamp := func(s string) model.Instant { t, _ := model.ParseInstant(s); return t }
	closed := stamp("2026-02-27T15:00:00+08:00")
	boardReceived := stamp("2026-02-27T15:20:00+08:00")
	published := stamp("2026-02-27T15:30:00+08:00")
	dailyReceived := stamp("2026-03-02T08:00:00+08:00")
	change := model.DecimalFromInt(1)
	row := ashareapi.SectorBoardRow{AccountDelivery: ashareapi.AccountDelivery{Upstream: "fixture", Received: boardReceived}, Position: 1, Code: "pt01801085", Zone: "Asia/Shanghai", ChangePercent: &change}
	basis := ashareapi.SectorClosingBasis{Code: row.Code, Position: row.Position, Received: row.Received, ClosedAt: closed, Day: "2026-02-27", BaseDay: "2026-02-26", Classification: "fixture", Version: "v1", Scope: "fixture", Published: model.Publication{At: &published}}
	past, now := model.DecimalFromInt(100), model.DecimalFromInt(101)
	base := ashareapi.SectorPrice{Product: ashareapi.SectorDaily, Code: row.Code, Upstream: row.Upstream, Zone: row.Zone, Date: basis.BaseDay, Last: &past, Received: dailyReceived}
	current := base
	current.Date, current.Last = basis.Day, &now
	pct, delta, err := row.CompareDaily(basis, base, current, dailyReceived.Time())
	if err != nil {
		return err
	}
	fmt.Println("合成日线涨幅", pct.RatString(), "%", "原报减复算", delta.RatString(), "个百分点")
	return nil
}
