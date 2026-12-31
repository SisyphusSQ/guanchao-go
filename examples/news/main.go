// 用自编快讯目录重放同秒发布、补发与撤回。只处理本地元数据。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/news"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func at(s string) *model.Instant {
	t := must(model.ParseInstant("2025-07-" + s + "+08:00"))
	return &t
}

func entry(id, version, when string) news.Entry {
	return news.Entry{Action: news.Release, Title: "示例条目", Origin: content.Origin{
		ID:        content.ID{Namespace: "desk", Value: id, Version: version},
		Publisher: "示例渠道", URL: "https://example.invalid/" + id + "/" + version,
		Published: model.Publication{At: at(when)},
	}}
}

func main() {
	ctx := context.Background()
	feed := news.Feed{Kind: news.Flash, Source: "desk", Channel: "经济", Language: "zh"}
	q := news.Query{Feed: feed, Times: model.TimeRange{Start: at("01T00:00:00").Time(), End: at("03T00:00:00").Time()}, PageSize: 1}
	load := func(rows ...news.Entry) *news.Index {
		data := must(json.Marshal([]news.Archive{{Feed: feed, Times: q.Times, Through: q.AsOf, Status: news.Complete, Rows: rows}}))
		return must(news.Read("demo-news", bytes.NewReader(data), nil))
	}
	var checkpoint news.Checkpoint
	seen := make(map[string]bool)
	consume := func(idx *news.Index) {
		for {
			page := must(idx.Changes(ctx, q, checkpoint))
			for _, record := range page.Result.Records {
				item := record.Value
				if seen[item.Key()] {
					log.Fatal("重复交付")
				}
				seen[item.Key()] = true
				fmt.Println(item.Origin.ID.Value, item.Origin.ID.Version, item.Action, "补发", item.BackfilledAt != nil)
			}
			// 本例在内存演示恢复。实际应用应将业务变更和续点一同提交。
			saved := must(page.Checkpoint.MarshalBinary())
			checkpoint = must(news.ParseCheckpoint(saved))
			if !page.More {
				return
			}
		}
	}

	a, b := entry("A", "1", "01T23:59:59"), entry("B", "1", "01T23:59:59")
	q.AsOf = at("02T00:00:00").Time()
	consume(load(a, b, b))

	late := entry("C", "1", "01T12:00:00")
	late.BackfilledAt = at("02T09:00:00")
	withdraw := entry("A", "2", "02T10:00:00")
	withdraw.Action, withdraw.Previous, withdraw.FirstPublished = news.Withdrawal, a.Origin.ID, a.Origin.Published
	q.AsOf = at("02T12:00:00").Time()
	final := load(withdraw, b, a, late)
	consume(final)

	// 仅对这组自编资料声明个人服务器定时离线用途。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := final.RegisterFlashFor(client, env); err != nil {
		log.Fatal(err)
	}
	selection := guanchao.Selection{Source: "demo-news", Method: model.MethodFile}
	full := must(guanchao.Query(ctx, client, news.FlashEndpoint(), selection, q))
	if len(seen) != len(full.Records) {
		log.Fatal("条目数不一致")
	}
	for _, row := range full.Records {
		if !seen[row.Value.Key()] {
			log.Fatal("缺少该版本")
		}
	}
	fmt.Println("已对上全部版本", len(seen))
}
