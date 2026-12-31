// 合成示例。两类警示分别保留，撤销一个原因不等于撤销该类别的全部警示。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func run(ctx context.Context, env guanchao.Environment) error {
	at, err := model.ParseInstant("2025-06-10T12:00:00+08:00")
	if err != nil {
		return err
	}
	q := security.HistoryQuery{
		Scope: security.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock},
		ID:    "same-issue", AsOf: at.Time(),
	}
	id := model.InstrumentID{Market: q.Scope.Market, Venue: q.Scope.Venue, Asset: q.Scope.Asset, Code: "000011"}
	// 这里使用一份事后核定的合成资料，只能在该版本公开后回看。
	notice := func(key string, category security.Risk, action security.WarningAction, ground, reported string, from, to model.Date) security.Period[security.Warning] {
		return security.Period[security.Warning]{
			Key: key, Reference: "sample-0609", Published: model.Publication{Day: "2025-06-09", Zone: "Asia/Shanghai"},
			Dates: model.DateRange{Start: from, End: to},
			Value: security.Warning{ID: q.ID, Instrument: id, Category: category, Action: action,
				Ground: ground, Reported: reported, Collected: at},
		}
	}
	book, err := security.NewWarningBook("my-notices", []security.Period[security.Warning]{
		notice("audit", security.OtherWarning, security.WarningApplied, "audit", "实施", "2025-06-03", "2025-06-03"),
		notice("penalty", security.OtherWarning, security.WarningContinued, "penalty", "继续实施", "2025-06-03", "2025-06-04"),
		notice("audit-end", security.OtherWarning, security.WarningRemoved, "audit", "撤销其中一项", "2025-06-04", "2025-06-04"),
		notice("class-end", security.OtherWarning, security.WarningCleared, "", "撤销全部其他风险警示", "2025-06-05", "2025-06-05"),
		notice("net", security.DelistingWarning, security.WarningApplied, "net", "实施", "2025-06-03", "2025-06-03"),
		notice("net-end", security.DelistingWarning, security.WarningCleared, "", "撤销退市风险警示", "2025-06-04", "2025-06-05"),
	})
	if err != nil {
		return err
	}
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := book.RegisterFor(client, env); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "my-notices", Method: model.MethodCompute}
	for _, d := range []model.Date{"2025-06-03", "2025-06-04", "2025-06-05", "2025-06-06"} {
		q.Day = d
		r, err := guanchao.Query(ctx, client, security.WarningEndpoint(), sel, q)
		if err != nil && !errors.Is(err, model.ErrPartial) {
			return err
		}
		for _, row := range r.Records {
			v := row.Value
			label := string(v.Risk)
			if label == "" {
				label = "未知"
			}
			fmt.Printf("%s %s 警示=%s 当日依据=%d 已结束=%d 缺口=%d\n", v.Day, v.ID, label, len(v.Current), len(v.Past), len(r.Failures))
		}
	}
	return nil
}

func main() {
	server := flag.Bool("server", false, "按本人服务器定时用途查询合成警示资料，不启动任务")
	flag.Parse()
	env := guanchao.Local
	if *server {
		env = guanchao.Server | guanchao.Scheduled
	}
	if err := run(context.Background(), env); err != nil {
		log.Fatal(err)
	}
}
