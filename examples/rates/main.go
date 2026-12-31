// 自编报价。按公开时点查询同日多个期限，保留缺失期限。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/rate"
)

func main() {
	server := flag.Bool("server", false, "按本人服务器定时用途查询合成资料，不启动任务")
	flag.Parse()
	env := guanchao.Local
	if *server {
		env = guanchao.Server | guanchao.Scheduled
	}
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	const day model.Date = "2024-03-06"
	dates := model.DateRange{Start: day, End: day}
	published, err := model.ParseInstant("2024-03-06T11:32:20+08:00")
	if err != nil {
		log.Fatal(err)
	}
	book, err := rate.NewBook("own-rates", rate.Data{Series: []rate.Series{{
		Definition: rate.Definition{
			Product: rate.FDR, Tenor: rate.OneWeek, Code: "FDR007",
			Valid: dates, Edition: "demo", Basis: rate.AnnualOnly, Reference: "own-dictionary",
		},
		Quotes: []rate.Quote{{
			Date: day, Published: model.Publication{At: &published},
			Version: "first", Reference: "own-fixing", Raw: "1.2500%", Unit: model.UnitPercent,
		}},
	}}})
	if err != nil {
		log.Fatal(err)
	}
	if err := book.RegisterRepoFor(client, env); err != nil {
		log.Fatal(err)
	}
	selection := guanchao.Selection{Source: "own-rates", Method: model.MethodCustom}
	q := rate.Query{Product: rate.FDR, Tenors: []rate.Tenor{rate.OneWeek, rate.TwoWeeks}, Dates: dates, AsOf: published.Time()}
	out, err := guanchao.Query(context.Background(), client, rate.RepoEndpoint(), selection, q)
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	for _, rec := range out.Records {
		f := rec.Value
		bp, err := f.Value.Convert(model.UnitBasisPoint, nil)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(f.Definition.Code, f.Quote.Date, f.Quote.Raw, bp.Normalized.Number, "bp")
	}
	for _, gap := range out.Failures {
		if !errors.Is(gap.Err, rate.ErrTenor) {
			log.Fatal(gap.Err)
		}
		fmt.Println(gap.Object, gap.Coverage.Dates.Start, "未覆盖")
	}
}
