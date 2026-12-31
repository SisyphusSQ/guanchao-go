// 合成截面和独立提供的同版分类档案。此示例不联网。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/top369"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func main() {
	const day model.Date = "2025-06-12"
	at := must(model.ParseInstant("2025-06-12T18:00:00+08:00"))
	dates := model.DateRange{Start: day, End: day}
	pub := model.Publication{Day: "2025-06-10", Zone: "Asia/Shanghai"}
	scope := security.Scope{Market: "CN", Venue: "XSHG", Asset: model.AssetStock}
	inst := model.InstrumentID{Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: "DEMO"}
	symbols := security.Snapshot{Scope: scope, Dates: dates, Published: pub, Complete: true, Entries: []security.Entry{{ID: "sample", Instrument: inst, Dates: dates}}}
	refs := must(security.NewDirectory("demo-symbols", []security.Snapshot{symbols}, scope))
	key := sector.Key{Market: scope.Market, System: string(top369.EMConcept), Kind: sector.Concept, Version: "demo-v1"}
	a := sector.Archive{Header: sector.Header{Key: key, Dates: dates, Published: pub, Edition: "one", Scope: "三个合成概念", Complete: true, Snapshot: true}}

	// 一个证券可以有多个概念标签。不能把板块净流入跨概念相加。
	var rows []top369.SectorFlow
	rawKey := key
	rawKey.Version = ""
	for i, code := range []string{"BK0001", "BK0002", "BK0003"} {
		a.Nodes = append(a.Nodes, sector.Node{Code: code, Level: 1})
		a.Rows = append(a.Rows, sector.Assignment{ID: "sample", Code: code, Enter: sector.Change{Day: day, Published: pub}})
		amount := must(model.ParseValue([]string{"10", "10.00", "-2"}[i], model.UnitCurrency, model.CurrencyCNY))
		change := must(model.ParseValue([]string{"-1.2", "1.30", "0"}[i], model.UnitPercent, ""))
		rows = append(rows, top369.SectorFlow{Key: rawKey, Day: day, Received: at, Zone: "Asia/Shanghai", Code: code, RawCode: code,
			CrossSection: true, Row: i + 1, Total: 3, ChangePercent: &change, Main: top369.FlowBand{Net: &amount}})
	}
	dir := must(sector.Read("demo-editions", bytes.NewReader(must(json.Marshal([]sector.Archive{a}))), refs))
	query := top369.FlowRankQuery{Key: key, Day: day, AsOf: at.Time(), Level: 1}
	v := must(top369.CompareSectorFlows(context.Background(), dir, query, rows))
	for _, b := range v.Boards {
		fmt.Printf("%s 原行 %d，涨幅名次 %d，主力净额名次 %d\n", b.Code, b.Reported.Row, b.ChangeRank, b.NetRank)
	}
}
