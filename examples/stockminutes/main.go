// 默认离线核对标识与产品。确认账户权限和费用后才可授权一次网络请求。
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
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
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
	source := flag.String("source", tickflow.Source, "选择 tickflow 或 ashareapi")
	days := flag.Int("days", 1, "最新交易日或 AShareAPI 的 5 日档")
	server := flag.Bool("server", false, "本人服务器")
	online := flag.Bool("online", false, "已确认本人产品、市场权限、人民币标的及额度，允许单次查询")
	label := flag.String("label", "", "只有核实标签与连续交易、收盘竞价分钟覆盖后才能填 start 或 end")
	ref := flag.String("reference", "", "标签和场次覆盖的公开证据编号")
	flag.Parse()
	terms := stock.MinuteTerms{Label: stock.Label(*label), Reference: *ref, Sessions: []calendar.SessionKind{calendar.Continuous, calendar.ClosingAuction}}
	if (*label == "") != (strings.TrimSpace(*ref) == "") || *label != "" && terms.Label != stock.StartLabel && terms.Label != stock.EndLabel {
		return model.ErrInvalidRequest
	}
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}
	query := stock.IntradayRequest{ID: id, Currency: model.CurrencyCNY, Days: *days}
	env := gc.Local
	if *server {
		env = gc.Server
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := func(name string) gc.TokenSource {
		key := ""
		if *online {
			key = os.Getenv(name)
		}
		return gc.NewTokenSource(gc.AccessToken{Value: key}, nil)
	}
	var c *gc.Client
	var err error
	switch *source {
	case tickflow.Source:
		if *days != 1 {
			return model.ErrUnsupported
		}
		c, err = tickflow.NewIntradayClient(tickflow.StockAccountConfig{Transport: tr, Token: token("TICKFLOW_API_KEY"), ConfirmedCNY: []model.InstrumentID{id}}, gc.WithEnvironment(env))
	case ashareapi.Source:
		c, err = ashareapi.NewAccountClient(ashareapi.AccountConfig{Transport: tr, Token: token("ASHAREAPI_KEY"), Products: []ashareapi.Product{ashareapi.StockMinute}}, gc.WithEnvironment(env))
	default:
		return model.ErrInvalidRequest
	}
	if err != nil {
		return err
	}
	s := gc.Selection{Method: model.MethodOnline, Use: admission.PersonalResearch, Source: *source}
	if !*online {
		fmt.Println("未联网，仅核对分时请求", s.Source, query.Days)
		return gc.Check(c, stock.IntradayEndpoint(), s, query)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, stock.IntradayEndpoint(), s, query)
	fmt.Println("分时", r.Completeness, "原报", len(r.Records), "缺口", len(r.Failures))
	if len(r.Records) == 0 || *label == "" {
		return err
	}
	plan, e := cn.Plan(id.Venue)
	if e != nil {
		return e
	}
	got, e := stock.AlignIntraday(id, plan, r, terms)
	fmt.Println("当日", got.Date, "已开始", len(got.Slots), "已结束缺点", got.Missing, "过往日期", len(got.Earlier), "未归位", len(got.Unplaced))
	return e
}
