// 本例只读取自编三地公告目录，逐页消费后恢复续点，不访问网络。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"strings"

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
	dates := model.DateRange{Start: "2026-05-08", End: "2026-05-09"}
	first := must(model.ParseInstant("2026-05-08T18:01:30+08:00"))
	later := must(model.ParseInstant("2026-05-09T09:00:00+08:00"))
	var scopes []security.Scope
	var listings []security.Snapshot
	var archives []disclosure.Archive
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scope := security.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock}
		id := model.InstrumentID{Market: scope.Market, Venue: venue, Asset: scope.Asset, Code: "DEMO"}
		scopes = append(scopes, scope)
		listings = append(listings, security.Snapshot{Scope: scope, Dates: dates, Published: model.Publication{Day: "2026-05-01", Zone: "Asia/Shanghai"},
			Complete: true, Entries: []security.Entry{{ID: security.ID(venue), Instrument: id}}})
		original := disclosure.Record{Instrument: id, Day: dates.Start, Event: disclosure.Original, Title: "示例会议", Issuer: "示例单位", Category: "会议",
			Origin: content.Origin{ID: content.ID{Namespace: "demo", Value: "010", Version: "1"}, Publisher: "示例渠道", Published: model.Publication{At: &first}}}
		correction := original
		correction.Day, correction.Event, correction.Parent = dates.End, disclosure.Correction, original.Origin.ID
		correction.Origin.ID.Version, correction.Origin.Published.At = "2", &later
		archives = append(archives, disclosure.Archive{Kind: disclosure.Notice, Source: "demo", Venue: venue, Dates: dates, Complete: true,
			Through: later.Time(), Rows: []disclosure.Record{correction, original}})
	}
	directory := must(security.NewDirectory("directory", listings, scopes...))
	idx := must(disclosure.Read("sample", bytes.NewReader(must(json.Marshal(archives))), directory))
	stock := must(idx.StockNotices(ctx, disclosure.Query{Dates: dates, AsOf: later.Time(), Security: security.ID(model.VenueXSHG)}))
	for _, r := range stock.Records {
		fmt.Printf("个股公告动作=%s，其他关联证券=%d\n", r.Value.Event, len(r.Value.Related))
	}
	// 示例有权读取该来源、该版本下指定的纯文本材料。目录本身不授予读取权。
	const text = "自编更正正文"
	latest := stock.Records[0].Value
	resource := must(latest.Resource(disclosure.DocumentRequest{Source: latest.Sources[0].Origin.ID, Part: "body", Kind: content.Transcript, AsOf: later.Time(), ExpectedBytes: int64(len(text))}))
	doc := must(content.OpenFile(ctx, resource, io.NopCloser(strings.NewReader(text)), 4096))
	n := must(io.Copy(io.Discard, doc))
	if err := doc.Close(); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("自编更正正文字节数=%d\n", n)
	var after disclosure.Checkpoint
	for _, end := range []model.Instant{first, later, later} {
		q := disclosure.Query{Dates: dates, AsOf: end.Time(), PageSize: 2}
		n := 0
		for {
			page := must(idx.Changes(ctx, q, after))
			// 业务侧处理完成后才保存候选续点。示例只在内存导出并读回。
			n += len(page.Result.Records)
			after = must(disclosure.ParseCheckpoint(must(page.Checkpoint.MarshalBinary())))
			if !page.More {
				break
			}
		}
		fmt.Printf("自编沪深北目录 截止=%v 新增证券版本=%d\n", end, n)
	}
}
