// 默认仅检查配置。确认对应产品权限、用途和剩余额度后，-online 才会查询一次。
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
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "未完全核实", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	mode := flag.String("mode", "quote", "quote 为 TickFlow 账户报价，day 为匿名滚动日线，minute 为 AShareAPI 账户分时")
	code := flag.String("index", "sh000300", "sh000300 或 sz399001")
	days := flag.Int("days", 1, "仅分时可选 1 或 5")
	online := flag.Bool("online", false, "已确认本人研究权限、来源条款和额度，允许一次请求")
	server := flag.Bool("server", false, "本人服务器环境")
	flag.Parse()
	// 仅按已核对的初始发布机构标注，不能据此推断现行编制方案版本。
	q := index.QuoteRequest{ID: model.InstrumentID{Market: "CN", Asset: "index"}}
	switch *code {
	case "sh000300":
		q.ID.Venue, q.ID.Code, q.Publisher = model.VenueXSHG, "000300", "上海证券交易所、深圳证券交易所"
	case "sz399001":
		q.ID.Venue, q.ID.Code, q.Publisher = model.VenueXSHE, "399001", "深圳证券交易所"
	default:
		return model.ErrInvalidRequest
	}
	if *days != 1 && *mode != "minute" {
		return model.ErrInvalidRequest
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	env := gc.Local
	if *server {
		env = gc.Server
	}
	token := func(name string) gc.TokenSource {
		key := ""
		if *online {
			key = os.Getenv(name)
		}
		return gc.NewTokenSource(gc.AccessToken{Value: key}, nil)
	}
	var c *gc.Client
	var err error
	s := gc.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	ep := index.ReportedQuoteEndpoint()
	switch *mode {
	case "quote":
		s.Source = tickflow.Source
		c, err = tickflow.NewIndexQuoteClient(tickflow.IndexQuoteConfig{Transport: tr, Token: token("TICKFLOW_API_KEY"), Confirmed: []index.QuoteRequest{q}}, gc.WithEnvironment(env))
	case "day":
		c, err = ashareapi.NewClient(ashareapi.Config{Transport: tr, Products: []ashareapi.Product{ashareapi.IndexRollingDays}}, gc.WithEnvironment(env))
		ep = index.RollingDaysEndpoint()
	case "minute":
		c, err = ashareapi.NewAccountClient(ashareapi.AccountConfig{Transport: tr, Token: token("ASHAREAPI_KEY"), Products: []ashareapi.Product{ashareapi.IndexMinute}}, gc.WithEnvironment(env))
	default:
		return model.ErrInvalidRequest
	}
	if err != nil {
		return err
	}
	mq := index.IntradayRequest{QuoteRequest: q, Days: *days}
	if !*online {
		fmt.Println("未联网，仅检查配置", s.Source, *mode, *code, q.Publisher)
		if *mode == "minute" {
			return gc.Check(c, index.IntradayEndpoint(), s, mq)
		}
		return gc.Check(c, ep, s, q)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if *mode == "minute" {
		r, e := gc.Query(ctx, c, index.IntradayEndpoint(), s, mq)
		dated := 0
		for _, row := range r.Records {
			if row.Value.At != nil {
				dated++
			}
		}
		fmt.Println("分钟原报", r.Completeness, "有日期", dated, "无日期", len(r.Records)-dated, "缺口", len(r.Failures))
		return e
	}
	r, e := gc.Query(ctx, c, ep, s, q)
	fmt.Println("指数原报", r.Completeness, "记录", len(r.Records), "缺口", len(r.Failures))
	for _, row := range r.Records {
		v := row.Value
		fmt.Println(v.Symbol, v.Date, "采集", v.Received, "来源时刻", v.At, "有点位", v.Last != nil, "量单位", v.VolumeUnit, "五分钟时效", v.FreshnessAt(v.Received.Time(), 5*time.Minute))
		if _, _, err := v.Change(8, model.RoundHalfEven); err == nil {
			fmt.Println("同一行有昨收，可以复算涨跌")
		}
	}
	return e
}
