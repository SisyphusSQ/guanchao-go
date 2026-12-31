// 合成指数在 6 月 9 日换入一只证券。另行核对 6 月 6 日已披露的权重，缺项不补零。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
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
	dates := model.DateRange{Start: "2025-06-06", End: "2025-06-09"}
	asOf := must(model.ParseInstant("2025-06-10T11:00:00+08:00"))
	proof := func(version string, day model.Date) index.Evidence {
		return index.Evidence{Version: version, Published: model.Publication{Day: day, Zone: "Asia/Shanghai"}, Collected: asOf}
	}
	announced := proof("directory-1", "2025-05-22")
	scope := security.Scope{Market: "CN", Venue: "XSHG", Asset: "stock"}
	var symbols []security.Entry
	var codes []index.SecurityCode
	for _, code := range []string{"000041", "000042", "000043"} {
		id := model.InstrumentID{Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: code}
		symbols = append(symbols, security.Entry{ID: security.ID("sample-" + code), Instrument: id})
		codes = append(codes, index.SecurityCode{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Code: id.Code})
	}
	table := must(security.NewDirectory("own-symbols", []security.Snapshot{{
		Scope: scope, Dates: dates, Published: announced.Published, Complete: true, Entries: symbols,
	}}, scope))
	key := index.Key{Market: "CN", Compiler: "sample", Code: "Q007", Version: "methods-1", Kind: index.Price, Currency: "CNY"}
	first := must(model.ParseValue("51.50%", model.UnitPercent, ""))
	second := must(model.ParseValue("0.485", model.UnitRatio, ""))
	series := index.Series{
		Info: index.Info{Key: key, Name: "示例双股", Scope: "自编资料", Effective: dates, Evidence: announced},
		Members: []index.MemberFile{
			{FileInfo: index.FileInfo{Complete: true, Evidence: proof("base", "2025-05-22")},
				Kind: index.FullList, Window: index.Window{Dates: dates},
				Rows: []index.MemberRow{{Security: codes[0]}, {Security: codes[1]}}},
			{FileInfo: index.FileInfo{Complete: true, Evidence: proof("change", "2025-06-06")},
				Kind: index.Changes, Temporary: true, Window: index.Window{Dates: model.DateRange{Start: dates.End, End: dates.End}},
				Rows: []index.MemberRow{{Action: index.Remove, Security: codes[1]}, {Action: index.Add, Security: codes[2]}}},
		},
		Weights: []index.WeightFile{
			{FileInfo: index.FileInfo{Complete: true, Evidence: proof("weight", "2025-06-06")}, Day: dates.Start,
				Rows: []index.WeightRow{{Security: codes[0], Weight: &first}, {Security: codes[1], Weight: &second}}},
		},
	}
	raw := must(json.Marshal([]index.Series{series}))
	directory := must(index.Read("own-index", bytes.NewReader(raw)))
	q := index.CompositionRequest{Key: key, Day: dates.End, AsOf: asOf.Time(), Securities: table}
	// 两类输入均允许本次关联计算。只注册计算端点，不同时开放两张原表。
	const env = gc.Server | gc.Scheduled | gc.Offline
	c := gc.NewClient(gc.WithEnvironment(env))
	if err := directory.RegisterHistoryFor(c, env); err != nil {
		log.Fatal(err)
	}
	sel := gc.Selection{Source: "own-index", Method: model.MethodCompute}
	r, err := gc.Query(ctx, c, index.HistoryEndpoint(), sel, index.HistoryRequest{CompositionRequest: q, WeightDay: dates.Start})
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	if len(r.Records) == 0 {
		log.Fatal("指定日未能恢复成分")
	}
	v := r.Records[0].Value
	fmt.Println("成员日", v.MemberDay, "权重日", v.WeightDay, r.Completeness)
	for _, f := range v.Applied {
		fmt.Println(f.Kind, "公告日", f.Evidence.Published.Day, "生效首日", f.Window.Dates.Start)
	}
	for _, p := range v.Positions {
		if p.Weight == nil {
			fmt.Println(p.Member.ID, "缺权重")
			continue
		}
		w := p.Weight.Value
		fmt.Println(p.Member.ID, w.Source.Number, w.Source.Unit, "原始比率", w.Normalized.Number)
	}
	for _, w := range v.ExtraWeights {
		fmt.Println(w.ID, "仅在权重表中", w.Value.Normalized.Number)
	}
}
