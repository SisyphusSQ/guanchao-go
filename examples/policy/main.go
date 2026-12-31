// 本例只从自编文件查询境内政策及监管目录，演示发布和施行日期的区别。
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

func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}

func main() {
	ctx := context.Background()
	start := must(model.ParseInstant("2025-06-01T00:00:00+08:00")).Time()
	end := must(model.ParseInstant("2025-06-04T00:00:00+08:00")).Time()
	feed := news.Feed{Kind: news.Policy, Source: "demo", Channel: "规章", Language: "zh"}
	entry := func(number string, published, effective model.Date) news.Entry {
		return news.Entry{
			Action: news.Release,
			Origin: content.Origin{Publisher: "示例公报", ID: content.ID{Namespace: "demo", Value: number, Version: "1"},
				Published: model.Publication{Day: published, Zone: "Asia/Shanghai"}},
			Regulation: &news.Regulation{Authority: "示例机关", Number: number, Category: "规章", Effective: effective},
		}
	}
	old, update := entry("001", "2025-06-01", "2025-06-02"), entry("002", "2025-06-03", "2025-07-01")
	update.Action, update.Previous = news.Update, old.Origin.ID
	update.Regulation.RepealsPrevious = "2025-07-01"
	span := model.TimeRange{Start: start, End: end}
	raw := must(json.Marshal([]news.Archive{{Feed: feed, Times: span, Through: end, Status: news.Complete, Rows: []news.Entry{old, update}}}))
	idx := must(news.Read("local-policy", bytes.NewReader(raw), nil))
	// 仅对这组自编资料声明个人服务器定时离线用途。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := idx.RegisterPolicyFor(c, env); err != nil {
		log.Fatal(err)
	}
	q := news.Query{Feed: feed, Times: span, AsOf: end, PolicyFilter: news.PolicyFilter{Authority: "示例机关", Category: "规章"}}
	sel := guanchao.Selection{Source: "local-policy", Method: model.MethodFile}
	result := must(guanchao.Query(ctx, c, news.PolicyEndpoint(), sel, q))
	for _, row := range result.Records {
		p := row.Value.Regulation
		dates := must(p.On("2025-06-04"))
		fmt.Println(p.Number, "施行日", dates.Effective, "废止前版日", dates.RepealsPrevious)
	}

	q.AsOf = must(model.ParseInstant("2025-06-02T00:00:00+08:00")).Time()
	first := must(idx.Changes(ctx, q, news.Checkpoint{}))
	// 成功处理首批后再使用续点。真实文件若不完整，Changes 会拒绝推进。
	q.AsOf = end
	second := must(idx.Changes(ctx, q, first.Checkpoint))
	fmt.Println("首批", len(first.Result.Records), "新增", len(second.Result.Records))
}
