// 本例只使用合成的证券资料和内存响应。不会连接 TickFlow，也不从环境读取凭据。
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

func main() {
	ids := []model.InstrumentID{
		{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.VenueXSHG, Code: "600000"},
		{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.VenueXSHE, Code: "000001"},
		{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.VenueBJSE, Code: "920000"},
	}
	at := time.Date(2026, 1, 5, 2, 0, 0, 0, time.UTC) // 上海 10:00
	universe, err := fixtureUniverse(ids, at)
	if err != nil {
		log.Fatal(err)
	}
	var rows []string
	for i, id := range ids {
		symbol, err := realtime.Symbol(id)
		if err != nil {
			log.Fatal(err)
		}
		rows = append(rows, fmt.Sprintf(`{"symbol":%q,"region":"CN","timestamp":%d,"last_price":10,"prev_close":9,"open":9,"high":11,"low":8,"volume":1,"amount":10}`, symbol, at.Add(-time.Duration(i)*time.Second).UnixMilli()))
	}
	recorder := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: `{"data":[` + strings.Join(rows, ",") + `]}`})
	c, err := tickflow.NewMarketQuoteClient(tickflow.MarketQuoteConfig{
		QuoteConfig: tickflow.QuoteConfig{Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: "synthetic"}, nil), Transport: recorder, ConfirmedCNY: ids,
			VolumeUnit: model.UnitShare, AmountUnit: model.UnitCurrency},
		ConfirmedPool: true, MinInterval: time.Minute,
	}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := stock.QueryReportedSnapshot(context.Background(), c, sel, stock.ReportedSnapshotRequest{
		Universe: universe, MembershipAt: at, Mode: stock.MarketPool, MaxAge: time.Minute, MaxSpan: time.Second,
	})
	fmt.Println("合成范围", r.Completeness, "名单已核", r.DenominatorKnown, "行情跨度", r.QuoteSpan, "接收跨度", r.CollectionSpan, "满足窗口", r.WithinWindow)
	for _, v := range r.Venues {
		fmt.Println(v.Venue, "应有", v.Expected, "上报", v.Reported, "遗漏", v.Missing, "未覆盖", v.Uncovered, "失败", v.Failed)
	}
	if err != nil {
		log.Fatal(err)
	}
}

// 每地仅构造一只已上市股票及可核实的交易状态。Complete 只针对这组合成范围。
func fixtureUniverse(ids []model.InstrumentID, at time.Time) (*security.Universe, error) {
	pub := model.Publication{Day: "2026-01-01", Zone: "Asia/Shanghai"}
	dates := model.DateRange{Start: "2026-01-05", End: "2026-01-05"}
	var snapshots []security.Snapshot
	var venues []*security.Halts
	for _, id := range ids {
		scope := security.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset}
		key := security.ID("example-" + id.Code)
		snapshots = append(snapshots, security.Snapshot{Scope: scope, Dates: dates, Published: pub, Complete: true, Entries: []security.Entry{{ID: key, Instrument: id}}})
		history, err := security.NewHistory("example", []security.Timeline{{Scope: scope, ID: key, Listings: []security.Period[security.Listing]{{Key: "listing", Dates: dates, Published: pub, Value: security.Listed}}}})
		if err != nil {
			return nil, err
		}
		info := calendar.Info{Market: id.Market, Venue: id.Venue, Zone: pub.Zone, Dates: dates, Source: "example", Method: model.MethodCustom, Origin: model.OriginRaw}
		slot := calendar.Session{Kind: calendar.Continuous, Period: model.TimeRange{Start: at.Add(-30 * time.Minute), End: at.Add(90 * time.Minute)}}
		cal, err := calendar.New(info, []calendar.Day{{Date: dates.Start, Published: pub, Status: calendar.Open, Sessions: []calendar.Session{slot}}})
		if err != nil {
			return nil, err
		}
		fact := security.Period[security.Halt]{Key: "state", Dates: dates, Published: pub, Value: security.Halt{Status: security.NoHalt}}
		h, err := security.NewHalts("example", cal, history, []security.HaltTimeline{{Scope: scope, ID: key, Periods: []security.Period[security.Halt]{fact}}})
		if err != nil {
			return nil, err
		}
		venues = append(venues, h)
	}
	d, err := security.NewDirectory("example", snapshots)
	if err != nil {
		return nil, err
	}
	return security.NewUniverse("example", d, venues...)
}
