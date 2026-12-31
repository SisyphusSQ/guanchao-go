// 用自编目录区分同一团队的个股与行业报告。查询仅在内存中处理元数据。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/research"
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
	days := model.DateRange{Start: "2025-06-01", End: "2025-06-03"}
	asOf := time.Date(2025, 6, 4, 0, 0, 0, 0, time.UTC)
	stock := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "001A"}
	scope := security.Scope{Market: stock.Market, Venue: stock.Venue, Asset: stock.Asset}
	directory := must(security.NewDirectory("demo-directory", []security.Snapshot{{
		Scope: scope, Dates: days, Complete: true, Published: model.Publication{Day: "2025-05-20", Zone: "Asia/Shanghai"},
		Entries: []security.Entry{{ID: "A", Instrument: stock}},
	}}, scope))
	industry := research.IndustryID{
		Key: sector.Key{Market: stock.Market, Kind: sector.Industry, System: "demo", Version: "2025"}, Code: "01",
	}
	firm := research.Party{ID: "I", Name: "示例机构"}
	author := research.Party{ID: "01", Name: "示例研究员"}
	report := func(id string) research.Report {
		return research.Report{
			Origin: content.Origin{
				ID:        content.ID{Namespace: "desk", Value: id, Version: "1"},
				Publisher: "示例渠道", URL: "https://example.invalid/" + id,
				Published: model.Publication{Day: days.Start, Zone: "Asia/Shanghai"},
			},
			Day: days.Start, Title: "示例专题", Institution: firm, Analysts: []research.Party{author},
		}
	}
	a, b, group := report("a"), report("b"), report("c")
	a.Stocks, b.Stocks = []model.InstrumentID{stock}, []model.InstrumentID{stock}
	group.Industries = []research.IndustryID{industry}
	stocks := research.Catalog{Source: "desk", Market: stock.Market, Kind: research.Stock}
	industries := research.Catalog{Source: "desk", Market: stock.Market, Kind: research.Industry}
	data := must(json.Marshal([]research.Archive{
		{Catalog: stocks, Dates: days, Through: asOf, Status: research.Complete, Rows: []research.Report{a, b, a}},
		{Catalog: industries, Dates: days, Through: asOf, Status: research.Complete, Rows: []research.Report{group}},
	}))

	idx := must(research.Read("demo-index", bytes.NewReader(data), directory))
	// 演示自建目录仅用于本人服务器的离线定时检索。
	const use = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(use))
	if err := idx.RegisterSearchFor(c, use); err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: "demo-index", Method: model.MethodFile}
	for _, q := range []research.Query{
		{Catalog: stocks, Dates: days, AsOf: asOf, Security: "A", Analyst: author, Institution: firm, PageSize: 1},
		{Catalog: industries, Dates: days, AsOf: asOf, Industry: industry, Analyst: author, Institution: firm, PageSize: 1},
	} {
		result := must(guanchao.Query(context.Background(), c, research.SearchEndpoint(), sel, q))
		fmt.Println(q.Catalog.Kind, len(result.Records), result.Completeness)
	}
}
