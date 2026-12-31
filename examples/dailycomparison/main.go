// 日线对照不同服务，另核对同一服务的原生周期和本地合成。默认离线。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	online := flag.Bool("personal-research", false, "已确认个人非商业用途、标的和本次额度")
	server := flag.Bool("server", false, "在本人服务器运行")
	sz := flag.Bool("shenzhen", false, "改用 000001.SZ")
	week := flag.Bool("week", false, "改核一月前四个自然周")
	flag.Parse()
	if !*online {
		fmt.Println("未联网。示例核对 2024 年 1 月日线，再比较同一服务的原生与合成周期。")
		return
	}
	id := model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.VenueXSHG, Code: "600519"}
	if *sz {
		id.Venue, id.Code = model.VenueXSHE, "000001"
	}
	period := stock.Month
	if *week {
		period = stock.Week
	}
	env := guanchao.Local
	if *server {
		env = guanchao.Server
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := run(ctx, env, id, period); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, env guanchao.Environment, id model.InstrumentID, period stock.Period) error {
	cal, err := cn.Plan(id.Venue)
	if err != nil {
		return err
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	ids := []model.InstrumentID{id}
	mt, err := moneytree.NewClient(moneytree.Config{Transport: tr, ConfirmedCNY: ids}, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	tf, err := tickflow.NewClient(tickflow.Config{Transport: tr, ConfirmedCNY: ids}, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	selectSource := func(source string) guanchao.Selection {
		return guanchao.Selection{Source: source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	}
	q := reconcile.Request{ID: id, Calendar: cal, AsOf: time.Now(), Dates: model.DateRange{Start: "2024-01-02", End: "2024-01-31"}}
	query := stock.DailyRequest{ID: id, Dates: q.Dates}
	a, err := stock.QueryDaily(ctx, mt, selectSource(moneytree.Source), query)
	if err != nil {
		return err
	}
	b, err := stock.QueryDaily(ctx, tf, selectSource(tickflow.Source), query)
	if err != nil {
		return err
	}
	// 仅确认未复权四价的比较口径，量额不推断一致。
	terms := reconcile.Terms{Prices: reconcile.SameScope, Trading: reconcile.UnknownScope, Reference: "m2-quality-paired"}
	daily, err := reconcile.DailyPairs(q, a, b, terms)
	fmt.Println("日线", daily, "待核", errors.Is(err, reconcile.ErrUnresolved))
	if err != nil && !errors.Is(err, reconcile.ErrUnresolved) {
		return err
	}
	bars := stock.BarRequest{ID: id, Calendar: cal, AsOf: q.AsOf, Dates: q.Dates, Period: period}
	bars.Dates.Start = "2024-01-01"
	if period == stock.Week {
		bars.Dates.End = "2024-01-28"
	}
	native, err := stock.QueryBars(ctx, tf, selectSource(tickflow.Source), bars)
	if err != nil {
		return err
	}
	computed, err := stock.Aggregate(ctx, tf, selectSource(tickflow.Source), bars, stock.Day)
	if err != nil {
		return err
	}
	terms.Reference = "stock-periods-tickflow"
	result, err := reconcile.BarPairs(id, period, native, computed, terms)
	fmt.Println("原生与合成", result, "待核", errors.Is(err, reconcile.ErrUnresolved))
	if err != nil && !errors.Is(err, reconcile.ErrUnresolved) {
		return err
	}
	return nil
}
