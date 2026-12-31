// 用自编档案回放调样和版本切换，证券、行业名称与代码均为合成示例。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func main() {
	ctx := context.Background()
	initial := model.Publication{Day: "2025-06-02", Zone: "Asia/Shanghai"}
	announced := model.Publication{Day: "2025-06-06", Zone: "Asia/Shanghai"}
	asOf := must(model.ParseInstant("2025-06-10T18:00:00+08:00")).Time()
	days := []model.Date{"2025-06-06", "2025-06-09", "2025-06-10"}
	scope := security.Scope{Market: "CN", Venue: "XSHE", Asset: model.AssetStock}
	stock := security.Entry{ID: "demo-A", Instrument: model.InstrumentID{
		Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: "00001A",
	}}
	refs := must(security.NewDirectory("demo-stocks", []security.Snapshot{{
		Scope: scope, Dates: model.DateRange{Start: days[0], End: days[2]}, Published: initial,
		Complete: true, Entries: []security.Entry{stock},
	}}, scope))

	key := sector.Key{Market: "CN", System: "示例分类", Kind: sector.Industry}
	move := sector.Change{Day: days[1], Published: announced}
	first := sector.Archive{
		Header: sector.Header{Key: key, Edition: "batch-1", Published: initial, Scope: "样例证券池",
			Dates: model.DateRange{Start: days[0], End: days[1]}, Complete: true},
		Nodes: []sector.Node{{Code: "A", Level: 1, Name: "甲"}, {Code: "A1", Level: 2, Parent: "A"}, {Code: "B", Level: 1, Name: "乙"}},
		Rows: []sector.Assignment{
			{ID: stock.ID, Code: "A1", Enter: sector.Change{Day: days[0], Published: initial}, Leave: &move},
			{ID: stock.ID, Code: "B", Enter: move},
		},
	}
	first.Key.Version = "v1"
	second := sector.Archive{
		Header: sector.Header{Key: key, Edition: "batch-2", Published: announced, Scope: "样例证券池",
			Dates: model.DateRange{Start: days[2], End: days[2]}, Complete: true},
		Nodes: []sector.Node{{Code: "C", Level: 1, Name: "乙"}},
		Rows:  []sector.Assignment{{ID: stock.ID, Code: "C", Enter: sector.Change{Day: days[2], Published: announced}}},
	}
	second.Key.Version = "v2"

	data := must(json.Marshal([]sector.Archive{first, second}))
	d := must(sector.Read("demo-sectors", bytes.NewReader(data), refs))
	const env = gc.Server | gc.Scheduled | gc.Offline
	c := gc.NewClient(gc.WithEnvironment(env))
	if err := d.RegisterHistoryFor(c, env); err != nil {
		log.Fatal(err)
	}
	if err := d.RegisterMembersFor(c, env); err != nil {
		log.Fatal(err)
	}
	sel := gc.Selection{Source: "demo-sectors", Method: model.MethodFile}
	history := must(gc.Query(ctx, c, sector.HistoryEndpoint(), sel, sector.HistoryRequest{Key: key, ID: stock.ID, Days: days, AsOf: asOf}))
	for _, record := range history.Records {
		v := record.Value
		path := v.Members[0].Paths[0]
		fmt.Println(v.Day, v.Key.Version, path.Nodes[0].Name, path.Nodes[len(path.Nodes)-1].Code)
	}
	for _, day := range days[:2] {
		r := must(gc.Query(ctx, c, sector.MembersEndpoint(), sel, sector.Query{Key: first.Key, Day: day, AsOf: asOf, Code: "A"}))
		fmt.Println(day, "甲行业成员数", len(r.Records[0].Value.Members))
	}
}
