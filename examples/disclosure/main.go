// 本例只使用自编索引和保留域名，不访问链接。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/disclosure"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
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
	dates := model.DateRange{Start: "2025-06-01", End: "2025-06-03"}
	asOf := must(model.ParseInstant("2025-06-04T08:00:00+08:00")).Time()
	venue := model.VenueXSHG
	scope := security.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock}
	stock := security.Entry{ID: "demo-A", Instrument: model.InstrumentID{Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: "00000A"}}
	directory := must(security.NewDirectory("demo-directory", []security.Snapshot{{
		Scope: scope, Dates: dates, Published: model.Publication{Day: "2025-05-29", Zone: "Asia/Shanghai"},
		Complete: true, Entries: []security.Entry{stock},
	}}, scope))
	original := content.ID{Namespace: "issuer-A", Value: "D001", Version: "1"}
	first := disclosure.Record{
		Instrument: stock.Instrument, Issuer: "示例发行人甲", Day: dates.Start, Title: "关于会议的公告", Category: "会议",
		Event: disclosure.Original, Canonical: original, Origin: content.Origin{
			ID: content.ID{Namespace: "office", Value: "01", Version: "1"}, Publisher: "示例发行人甲",
			URL: "https://example.invalid/release?id=1", Published: model.Publication{Day: dates.Start, Zone: "Asia/Shanghai"},
		},
	}
	mirror := first
	mirror.Origin.ID = content.ID{Namespace: "desk", Value: "X3", Version: "1"}
	mirror.Origin.Publisher = "示例索引乙"
	mirror.Origin.URL = "https://example.invalid/desk/X3"
	fix := first
	fix.Event, fix.Parent, fix.Canonical.Value = disclosure.Correction, original, "D002"
	fix.Reason = "会议时间有误"
	fix.Day, fix.Title = dates.End, "关于会议时间的更正公告"
	fix.Origin.ID.Value, fix.Origin.URL, fix.Origin.Published.Day = "02", "https://example.invalid/release?id=2", dates.End
	hint := mirror
	hint.Category, hint.Title, hint.Canonical = "公司资料", "公司资料变更提示", content.ID{}
	hint.Origin.ID.Value, hint.Origin.URL = "F1", "https://example.invalid/desk/F1"

	// 仅为这份自编资料声明各个窗口的完整性。
	archive := func(kind disclosure.Kind, rows ...disclosure.Record) disclosure.Archive {
		return disclosure.Archive{Kind: kind, Venue: venue, Source: rows[0].Origin.ID.Namespace,
			Dates: dates, Through: asOf, Complete: true, Rows: rows}
	}
	raw := must(json.Marshal([]disclosure.Archive{
		archive(disclosure.Notice, first, fix), archive(disclosure.Notice, mirror), archive(disclosure.Hint, hint),
	}))
	index := must(disclosure.Read("demo-archive", bytes.NewReader(raw), directory))
	// 本例的自编资料允许本人离线、定时、后台读取。公告和 F10 提示独立登记。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := index.RegisterNoticesFor(c, env); err != nil {
		log.Fatal(err)
	}
	if err := index.RegisterHintsFor(c, env); err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: "demo-archive", Method: model.MethodFile}
	q := disclosure.Query{Dates: dates, AsOf: asOf, Venue: venue, Security: stock.ID, PageSize: 1}
	notices, err := guanchao.Query(ctx, c, disclosure.NoticeEndpoint(), sel, q)
	for _, row := range notices.Records {
		item := row.Value
		fmt.Println(item.Day, item.ID.Value, item.Event, "来源数", len(item.Sources))
	}
	if err != nil {
		log.Fatal("公告未查全 ", err)
	}
	q.Parent = original
	changes := must(guanchao.Query(ctx, c, disclosure.NoticeEndpoint(), sel, q))
	fmt.Println("已关联的后续动作数", len(changes.Records))
	history := must(index.History(ctx, disclosure.HistoryQuery{Security: stock.ID, Venue: venue, Dates: dates, AsOf: asOf, Reference: original}))
	for _, row := range history.Records {
		fmt.Println("动作", row.Value.Event, "直接后继数", len(row.Value.Next))
	}
	q.Parent, q.Category = content.ID{}, "公司资料"
	hints := must(guanchao.Query(ctx, c, disclosure.HintEndpoint(), sel, q))
	for _, row := range hints.Records {
		for _, source := range row.Value.Sources {
			fmt.Println(source.Category, source.Origin.Publisher)
		}
	}
}
