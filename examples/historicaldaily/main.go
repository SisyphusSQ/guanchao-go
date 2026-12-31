// 默认离线核实三天的历史身份。确认用途、日期和币种后可查询最后交易日原价。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	online := flag.Bool("personal-research", false, "已核实身份、人民币币种及应报日期，本人有权用于非商业研究并同意消耗匿名额度")
	scheduled := flag.Bool("scheduled", false, "在本人控制的服务器上定时运行")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := run(ctx, *online, *scheduled); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, online, scheduled bool) error {
	s := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock}
	id := model.InstrumentID{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Code: "688086"}
	q := stock.HistoricalDailyRequest{Scope: s, ID: "example-issuer", Days: []model.Date{"2023-06-30", "2023-07-06", "2023-07-07"}, AsOf: time.Now()}
	// 以组合资料可用的时刻进行回顾，不把事后披露回填到交易当日。
	known, err := model.ParseInstant(q.AsOf.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	pub := model.Publication{At: &known}
	line := security.Timeline{Scope: s, ID: q.ID}
	var snapshots []security.Snapshot
	for i, phase := range []security.Listing{security.DelistingPeriod, security.TradingEnded, security.Delisted} {
		day := q.Days[i]
		dates := model.DateRange{Start: day, End: day}
		line.Listings = append(line.Listings, security.Period[security.Listing]{Key: string(phase), Value: phase, Published: pub, Dates: dates, Reference: "SH-2023-054+2024-026"})
		if phase != security.Delisted {
			snapshots = append(snapshots, security.Snapshot{Scope: s, Dates: dates, Published: pub, Entries: []security.Entry{{ID: q.ID, Instrument: id, ShortName: "退市紫晶"}}})
		}
	}
	h, err := security.NewHistory("public-notices", []security.Timeline{line})
	if err != nil {
		return err
	}
	d, err := security.NewDirectory("notice-identities", snapshots, s)
	if err != nil {
		return err
	}
	if !online {
		for _, day := range q.Days {
			r, err := h.StockAt(ctx, d, security.HistoryQuery{Scope: s, ID: q.ID, Day: day, AsOf: q.AsOf})
			if err != nil {
				return err
			}
			fmt.Println(day, r.Records[0].Value.Listing.Value)
		}
		return nil
	}
	env := guanchao.Local
	if scheduled {
		env = guanchao.Server | guanchao.Scheduled
	}
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	periods := []moneytree.HistoricalCNY{{ID: id, Dates: line.Listings[0].Dates, Reference: "SH-2023-054"}}
	c, err := moneytree.NewHistoricalClient(moneytree.Config{Transport: transport}, periods, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: moneytree.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	result, err := stock.QueryHistoricalDaily(ctx, c, sel, h, d, q)
	for _, state := range result.States {
		fmt.Println("身份", state.Meta.Coverage.Dates, state.Completeness, state.Err())
	}
	for _, item := range result.Quotes {
		fmt.Printf("日线 %s 至 %s 记录=%d 缺日=%d 跳过=%t 错误=%v\n", item.Request.Dates.Start, item.Request.Dates.End, len(item.Daily.Result.Records), len(item.Daily.Gaps), item.Skipped, item.Err)
	}
	return err
}
