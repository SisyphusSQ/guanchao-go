// 默认离线显示拟查询的交易日。显式声明个人非商业研究用途后只发一次请求。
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
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	direct := flag.Bool("personal-research", false, "已获权用于本人非商业研究，已核对所选证券及期间，读取一次原报")
	period := flag.String("period", "week", "原生周期 day、week 或 month")
	flag.Parse()
	series := tickflow.BeijingSeries{
		ID:     model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920000"},
		Period: stock.Period(*period), Dates: model.DateRange{Start: "2025-11-01", End: "2025-11-30"}, Reference: "bj-map-214",
	}
	dates := series.Dates
	switch series.Period {
	case stock.Week:
		dates.Start = "2025-11-03"
	case stock.Day, stock.Month:
	default:
		log.Fatal("周期必须为 day、week 或 month")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cal, err := cn.Plan(series.ID.Venue)
	if err != nil {
		log.Fatal(err)
	}
	q := stock.BarRequest{ID: series.ID, Period: series.Period, Dates: dates, Calendar: cal, AsOf: time.Now()}
	trading, err := cal.TradingDays(ctx, dates, q.AsOf)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s %s 在 %s 至 %s 计划交易 %d 日\n", q.ID, q.Period, dates.Start, dates.End, len(trading.Records))
	if !*direct {
		return
	}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := tickflow.NewBeijingClient(tickflow.Config{Transport: tr}, []tickflow.BeijingSeries{series})
	if err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := guanchao.Query(ctx, c, tickflow.BeijingBarsEndpoint(), sel, q)
	fmt.Printf("来源 %s，状态 %s，采集 %v，原报 %d 条\n", r.Meta.Source, r.Completeness, r.Meta.Collected, len(r.Records))
	for _, f := range r.Failures {
		fmt.Printf("待核 %v，字段 %s，原因 %v\n", f.Coverage.Dates, f.Object, f.Err)
	}
	if err != nil && !(errors.Is(err, model.ErrPartial) && len(r.Failures) == 1 && errors.Is(err, model.ErrUnitMismatch)) {
		log.Fatal(err)
	}
	for _, item := range r.Records {
		v := item.Value
		fmt.Printf("自然区间 %v，末日 %s，版本 %s，量额单位已核实 %t\n", v.Window, v.Date, v.Version, v.UnitReference != "")
	}
}
