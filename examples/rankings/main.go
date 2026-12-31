// 两个合成概念板块。乙同时属于两个板块，丁确认停牌，戊有行情但没有资金记录。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func cash(raw string) *model.Value {
	v := must(model.ParseValue(raw, model.UnitCurrency, model.CurrencyCNY))
	return &v
}

func main() {
	ctx := context.Background()
	c := guanchao.NewClient()
	const day model.Date = "2025-06-06"
	dates := model.DateRange{Start: day, End: day}
	pub := model.Publication{Day: day, Zone: "Asia/Shanghai"}
	cutoff := must(model.ParseInstant("2025-06-07T08:00:00+08:00")).Time()
	scope := security.Scope{Market: "CN", Venue: "XSHG", Asset: model.AssetStock}
	symbols := security.Snapshot{Scope: scope, Dates: dates, Published: pub, Complete: true}
	key := sector.Key{Market: "CN", System: "自编主题", Kind: sector.Concept, Version: "v1"}
	a := sector.Archive{
		Header: sector.Header{Key: key, Dates: dates, Published: pub, Edition: "sample", Scope: "六只示例股票", Complete: true, Snapshot: true},
		Nodes:  []sector.Node{{Code: "A", Level: 1}, {Code: "B", Level: 1}},
	}
	def := flow.OrderDefinition{Band: "大单", Criteria: "单笔金额至少 1 元", Direction: "主动买入减主动卖出",
		Method: "示例算法", Currency: model.CurrencyCNY, Kind: flow.Estimate}
	var ids []model.InstrumentID
	var orders []flow.OrderFlow
	set := stock.QuoteSet{Venue: scope.Venue}
	for i, row := range []struct {
		id                        security.ID
		boards, rate, net, amount string
	}{
		{"甲", "A", "2", "8", "100"},
		{"乙", "AB", "2", "4", "50"},
		{"丙", "A", "-1", "-2", "50"},
		{"丁", "A", "", "", ""},
		{"戊", "B", "0", "", ""},
		{"己", "B", "-2", "-1", "150"},
	} {
		id := model.InstrumentID{Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: fmt.Sprintf("DEMO%d", i)}
		ids = append(ids, id)
		symbols.Entries = append(symbols.Entries, security.Entry{ID: row.id, Instrument: id})
		for _, code := range row.boards {
			a.Rows = append(a.Rows, sector.Assignment{ID: row.id, Code: string(code), Enter: sector.Change{Day: day, Published: pub}})
		}
		q := stock.QuoteInput{ID: id, Date: day, Basis: stock.Unadjusted, NoQuote: row.id == "丁"}
		if !q.NoQuote {
			rate := must(model.ParseValue(row.rate, model.UnitPercent, ""))
			q.Fields.Last, q.Fields.ChangeRate = cash("20"), &rate
		}
		set.Rows = append(set.Rows, stock.QuoteObservation{QuoteInput: q, Precision: model.PrecisionDate})
		if row.net != "" {
			orders = append(orders, flow.OrderFlow{ID: id, Point: flow.FlowPoint{Date: day}, Frequency: flow.Daily,
				Evidence:   flow.FlowEvidence{Publisher: "示例", Reference: "自编", Version: "v1", Published: pub},
				Definition: def, Amounts: flow.Amounts{ReportedNet: cash(row.net)}, Turnover: cash(row.amount)})
		}
	}

	refs := must(security.NewDirectory("demo-symbols", []security.Snapshot{symbols}, scope))
	dir := must(sector.Read("demo-boards", bytes.NewReader(must(json.Marshal([]sector.Archive{a}))), refs))
	cal := must(calendar.New(calendar.Info{Source: "demo-days", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: dates,
		Market: scope.Market, Venue: scope.Venue, Zone: "Asia/Shanghai"}, []calendar.Day{{Date: day, Status: calendar.Open, Published: pub}}))
	if err := must(flow.NewSecurityFlowSource("demo-money", 2, orders...)).Register(c); err != nil {
		log.Fatal(err)
	}
	if err := must(stock.NewQuoteSource("demo-quotes", day, "close", 2, set)).Register(c); err != nil {
		log.Fatal(err)
	}
	w := stock.QuoteWindow{Day: day, AsOf: must(model.ParseInstant("2025-06-06T15:00:00+08:00")).Time(), Version: "close"}
	s := must(stock.QuerySnapshot(ctx, c, guanchao.Selection{Source: "demo-quotes", Method: model.MethodCustom},
		stock.SnapshotRequest{QuoteWindow: w, IDs: ids}))
	// 示例另有丁整日停牌的明确记录。真实数据可用带交易状态的股票池，不能从缺价推断。
	for i, item := range s.Venues[0].Items {
		if item.ID == ids[3] {
			s.Venues[0].Items[i].Trading = security.Halted
		}
	}

	r, err := dir.Rankings(ctx, c, sector.RankingQuery{
		Key: key, Level: 1, Day: day, AsOf: cutoff, Frames: []sector.RankingFrame{{Quotes: s, Published: pub, Close: true}},
		Flow: &sector.RankingFlow{Selection: guanchao.Selection{Source: "demo-money", Method: model.MethodCustom},
			Publisher: "示例", Definition: def, Calendars: map[model.Venue]*calendar.Calendar{scope.Venue: cal}},
	})
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	for _, b := range r.Days[0].Boards {
		fmt.Printf("%s 涨跌平停 %d/%d/%d/%d 等权涨幅 %v 名次 %d 领涨 %v 净额 %v 成交额 %v 资金名次 %d 仅行情 %d\n",
			b.Code, b.Up, b.Down, b.Flat, b.Halted, b.Mean, b.Rank, b.Leaders, b.Flow.Net, b.Flow.Turnover, b.Flow.NetRank, b.Flow.QuoteOnly)
	}
	fmt.Println("并集成员", r.Union.Members, "有效交集", r.Union.Matched, "净额", r.Union.Net, "部分覆盖", errors.Is(err, model.ErrPartial))
}
