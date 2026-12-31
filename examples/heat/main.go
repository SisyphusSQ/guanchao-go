// 用自编榜单和编辑标签回放名次变化。所有股票、分数及归因均为合成样本。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/heat"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}

func at(s string) *model.Instant {
	v := must(model.ParseInstant("2025-06-09T" + s + ":00+08:00"))
	return &v
}

func header(id, clock string) heat.Header {
	return heat.Header{Day: "2025-06-09", Scope: "示例股票池", Status: heat.Complete,
		Origin: content.Origin{ID: content.ID{Namespace: "desk", Value: id, Version: "1"},
			Publisher: "示例栏目", Published: model.Publication{At: at(clock)}}}
}

func main() {
	ctx := context.Background()
	scope := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock}
	var entries []security.Entry
	for _, id := range []security.ID{"A", "B", "C", "D"} {
		entries = append(entries, security.Entry{ID: id, Instrument: model.InstrumentID{
			Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: "demo-" + string(id)}})
	}
	day := model.Date("2025-06-09")
	directory := must(security.NewDirectory("demo-stocks", []security.Snapshot{{
		Scope: scope, Dates: model.DateRange{Start: day, End: day}, Published: model.Publication{At: at("08:00")},
		Complete: true, Entries: entries,
	}}, scope))

	def := heat.Definition{Name: "人气榜", Frequency: "每小时", Method: "样例 v1 前三席，同分并列"}
	early := heat.Snapshot{Edition: heat.Edition{Header: header("morning", "10:01"), Definition: def, Observed: at("10:00")},
		Rows: []heat.Entry{{ID: "A", Rank: 1}, {ID: "B", Rank: 2}, {ID: "C", Rank: 2}}}
	late := heat.Snapshot{Edition: heat.Edition{Header: header("noon", "11:01"), Definition: def, Observed: at("11:00")},
		Rows: []heat.Entry{{ID: "B", Rank: 1}, {ID: "A", Rank: 2}, {ID: "D", Rank: 3}}}
	reason := heat.LabelSet{Header: header("notes", "11:15"), ID: "B", Kind: heat.LimitReason,
		Rows: []heat.Tag{{Text: "样例订单消息", Attribution: heat.Editorial, By: "示例编辑"}}}
	raw := must(json.Marshal(heat.Archive{Rankings: []heat.Snapshot{early, late}, Labels: []heat.LabelSet{reason}}))
	idx := must(heat.Read("demo-file", bytes.NewReader(raw), directory, nil))

	asOf := at("11:15").Time()
	result := must(idx.Compare(ctx, early.Origin.ID, late.Origin.ID, asOf))
	for _, c := range result.Changes {
		if c.Delta == nil {
			fmt.Println(c.ID, c.State)
			continue
		}
		fmt.Printf("%s %d → %d (%+d) 前榜并列 %t\n", c.ID, c.Previous.Rank, c.Current.Rank, *c.Delta, *c.Previous.Tied)
	}
	labels := must(idx.Labels(ctx, heat.LabelQuery{ID: "B", Day: day, Kind: heat.LimitReason, AsOf: asOf}))
	for _, record := range labels.Records {
		v := record.Value
		for _, tag := range v.Rows {
			fmt.Println(v.ID, v.Origin.Publisher, v.Origin.Published.At, tag.Attribution, tag.By, tag.Text)
		}
	}
}
