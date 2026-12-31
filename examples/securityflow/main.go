// 默认只演示自有资金记录在两个截止点的回放。-online 仅供已获权的本人账户。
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
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	live := flag.Bool("online", false, "已有本人 PRO 个股资金流向和一次调用预算")
	server := flag.Bool("server", false, "本人获准服务器非交互使用")
	flag.Parse()
	env := gc.Local
	if *server {
		env = gc.Server | gc.Scheduled
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var err error
	if *live {
		err = online(ctx, env)
	} else {
		err = replay(ctx, env|gc.Offline)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func online(ctx context.Context, env gc.Environment) error {
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := qs.Config{Products: []qs.Product{qs.MoneyFlows}, Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}
	c, err := qs.NewClient(cfg, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	s := gc.Selection{Source: qs.Source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	q := qs.MoneyFlowQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}, TradeDate: "2025-09-19", ConfirmedCNY: true}
	r, err := gc.Query(ctx, c, qs.MoneyFlowEndpoint(), s, q)
	fmt.Println("单日供应商估算", r.Completeness, "原报", len(r.Records), "待核", len(r.Failures))
	for _, record := range r.Records {
		for _, b := range record.Value.Bands {
			if b.BuyAmount == nil || b.SellAmount == nil || b.BuyAmount.Number == nil || b.SellAmount.Number == nil {
				continue
			}
			_, e := b.BuyAmount.Number.Sub(*b.SellAmount.Number)
			if e != nil {
				return e
			}
			fmt.Println("可复算该档买卖差额（万元）", b.Definition.Band)
		}
	}
	return err
}

func replay(ctx context.Context, env gc.Environment) error {
	id := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "DEMO"}
	day := model.Date("2025-09-19")
	yuan := func(n int64) *model.Value {
		v := model.DecimalFromInt(n)
		return &model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Number: &v}
	}
	raw := flow.OrderFlow{ID: id, Frequency: flow.Daily, Point: flow.FlowPoint{Date: day},
		Definition: flow.OrderDefinition{Kind: flow.Estimate, Band: "large", Currency: model.CurrencyCNY, Criteria: "合成单笔 50 万及以上", Method: "sample", Direction: "买入减卖出"},
		Evidence:   flow.FlowEvidence{Publisher: "sample", Reference: "example", Version: "v1", Published: model.Publication{Day: day, Zone: "Asia/Shanghai"}},
		Amounts:    flow.Amounts{Buy: yuan(800000), Sell: yuan(650000)}}
	fix := raw
	fix.Evidence.Version, fix.Evidence.Replaces, fix.Evidence.Published.Day = "v2", "v1", "2025-09-22"
	fix.Amounts.Sell = yuan(950000)
	s, err := flow.NewSecurityFlowSource("sample-flow", 1, raw, fix)
	if err != nil {
		return err
	}
	c := gc.NewClient(gc.WithEnvironment(env))
	if err = s.RegisterFor(c, env); err != nil {
		return err
	}
	dates := model.DateRange{Start: day, End: day}
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "sample-calendar", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: dates}, []calendar.Day{{Date: day, Status: calendar.Open, Published: model.Publication{Day: "2025-09-01", Zone: "Asia/Shanghai"}}})
	if err != nil {
		return err
	}
	q := flow.SecurityFlowQuery{Calendar: cal, SecurityFlowRequest: flow.SecurityFlowRequest{ID: id, Band: raw.Definition.Band, Frequency: flow.Daily, Dates: dates}}
	for _, d := range []int{20, 23} {
		q.AsOf = time.Date(2025, 9, d, 0, 0, 0, 0, time.UTC)
		report, err := flow.QuerySecurityFlows(ctx, c, gc.Selection{Source: "sample-flow", Method: model.MethodCustom}, q)
		if err != nil {
			return err
		}
		for _, v := range report.Result.Records {
			fmt.Println("合成日期", day, "可见版本", v.Value.Raw.Evidence.Version, "该档差额（元）", v.Value.Net)
		}
	}
	return nil
}
