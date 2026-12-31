// 本例只使用自编的问答和调研元数据，不访问平台或原文。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/interaction"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func publication(day model.Date) model.Publication {
	return model.Publication{Day: day, Zone: "Asia/Shanghai"}
}

func origin(id string, day model.Date) content.Origin {
	return content.Origin{
		ID: content.ID{Namespace: "demo-channel", Value: id, Version: "1"}, Publisher: "示例渠道",
		URL: "https://example.invalid/" + id, Published: publication(day),
	}
}

func main() {
	ctx := context.Background()
	before := must(model.ParseInstant("2025-07-02T08:00:00+08:00")).Time()
	after := must(model.ParseInstant("2025-07-04T08:00:00+08:00")).Time()
	dates := model.DateRange{Start: "2025-07-01", End: "2025-07-01"}
	scope := security.Scope{Market: "CN", Venue: "XSHE", Asset: model.AssetStock}
	inst := model.InstrumentID{Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: "0000A"}
	directory := must(security.NewDirectory("demo-dir", []security.Snapshot{{
		Scope: scope, Dates: dates, Published: publication("2025-06-30"),
		Complete: true, Entries: []security.Entry{{ID: "A", Instrument: inst}},
	}}, scope))
	ask := interaction.Version{Origin: origin("q1", dates.Start), Access: interaction.Metadata}
	reply := interaction.Version{Origin: origin("r1", "2025-07-03"), Access: interaction.Metadata}
	reply.Origin.Publisher = "示例发行人甲"
	question := interaction.Question{
		Instrument: inst, Company: "甲", Day: dates.Start, ReplyStatus: interaction.Complete,
		Ask:     interaction.Message{Sent: ask.Origin.Published, Versions: []interaction.Version{ask}},
		Replies: []interaction.Message{{ReplyTo: ask.Origin.ID, Sent: reply.Origin.Published, Versions: []interaction.Version{reply}}},
	}
	n := 4
	report := interaction.Report{
		Origin: origin("event", "2025-07-03"), Method: "现场", Place: "会议室", Reported: &n,
		DetailStatus: interaction.Partial, Details: []interaction.Institution{{ID: "X"}, {ID: "X"}, {Anonymous: true}},
	}
	visit := interaction.Session{ID: "meeting-1", Instrument: inst, Company: "甲", Day: dates.Start, Reports: []interaction.Report{report}}
	base := interaction.Archive{Source: "demo-channel", Venue: scope.Venue, Dates: dates, Status: interaction.Complete, Through: after}
	qa, research := base, base
	qa.Kind, qa.Questions = interaction.QA, []interaction.Question{question}
	research.Kind, research.Sessions = interaction.Survey, []interaction.Session{visit}
	raw := must(json.Marshal([]interaction.Archive{qa, research}))
	idx := must(interaction.Read("demo-archive", bytes.NewReader(raw), directory))
	// 仅对这组自编资料声明个人服务器定时离线用途。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := idx.RegisterQAFor(client, env); err != nil {
		log.Fatal(err)
	}
	if err := idx.RegisterSurveysFor(client, env); err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: "demo-archive", Method: model.MethodFile}
	q := interaction.Query{Venue: scope.Venue, Source: base.Source, Security: "A", Dates: dates, AsOf: before}
	first := must(idx.Questions(ctx, q))
	q.AsOf = after
	last := must(guanchao.Query(ctx, client, interaction.QAEndpoint(), sel, q))
	fmt.Println("答复公开前后", first.Records[0].Value.State, last.Records[0].Value.State)
	visits, err := guanchao.Query(ctx, client, interaction.SurveyEndpoint(), sel, q)
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	fmt.Println("调研覆盖", visits.Completeness)
	for _, row := range visits.Records {
		for _, r := range row.Value.Reports {
			c := r.Counts()
			if r.Reported != nil {
				fmt.Println("原报机构", *r.Reported)
			}
			fmt.Println("明细行", c.Rows, "已识别机构", c.Identified, "重复", c.Repeated, "未识别", c.Unidentified)
		}
	}
}
