// 只在明确授权后读取一只股票、一个历史交易日的一个分钟周期。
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
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "未完全核实", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	date := flag.String("date", "2026-01-05", "已核实权益、身份及在市期间的上海历史交易日")
	p := flag.String("period", "5m", "1m、5m、15m、30m 或 60m")
	label := flag.String("label", "", "已独立核实标签方向及两场连续分桶时填 start 或 end")
	ref := flag.String("reference", "", "标签和场次的公开依据编号")
	server := flag.Bool("server", false, "本人控制的服务器")
	online := flag.Bool("online", false, "已确认本人对应市场、日期和周期的产品权限、用途及剩余额度，发一次请求")
	flag.Parse()
	direction := stock.Label(*label)
	if (*label == "") != (strings.TrimSpace(*ref) == "") || *label != "" && direction != stock.StartLabel && direction != stock.EndLabel {
		return model.ErrInvalidRequest
	}
	q := stock.MinuteHistoryRequest{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}, Date: model.Date(*date), Period: stock.Period(*p), Currency: model.CurrencyCNY}
	env := gc.Local
	if *server {
		env = gc.Server
	}
	key := ""
	if *online {
		key = os.Getenv("TICKFLOW_API_KEY")
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := tickflow.NewMinuteHistoryClient(tickflow.MinuteHistoryConfig{Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Transport: tr, Confirmed: []stock.MinuteHistoryRequest{q}}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	s := gc.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !*online {
		if err := gc.Check(c, stock.MinuteHistoryEndpoint(), s, q); err != nil {
			return err
		}
		fmt.Println("只核对历史分钟请求，未联网", q.Date, q.Period)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, stock.MinuteHistoryEndpoint(), s, q)
	fmt.Println("历史分钟", r.Completeness, "报告行", len(r.Records), "缺口", len(r.Failures))
	if len(r.Records) == 0 || direction == "" {
		return err
	}
	plan, e := cn.Plan(q.ID.Venue)
	if e != nil {
		return e
	}
	got, e := stock.AlignMinuteHistory(q, plan, r, direction, *ref)
	fmt.Println("窗口", len(got.Windows), "缺报", got.Missing, "单列", len(got.At0930), "未归位", len(got.Unplaced))
	return e
}
