// 用自建的股份登记和解禁资料回放历史余额。数量与日期均为合成示例。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var id = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000007"}

func notice(batch, version, previous string, day model.Date) equity.Disclosure {
	return equity.Disclosure{ID: id, PlanID: batch, Version: version, Replaces: previous, Reference: batch + "-" + version,
		Published: model.Publication{Day: day, Zone: "Asia/Shanghai"}}
}

func shares(n int64) model.Value {
	v := model.DecimalFromInt(n)
	return model.Value{Number: &v, Unit: model.UnitShare}
}

func main() {
	// 已确认解禁一万股，另有锁定，公告明示净转为无限售条件的只有七千五百股。
	first := notice("block", "plan", "", "2024-05-20")
	later := notice("block", "postponed", "plan", "2024-06-02")
	actual := notice("block", "confirmed", "postponed", "2024-06-11")
	unlocks := []equity.Unlock{
		{Disclosure: first, Class: equity.AShare, Stage: equity.Proposed, Planned: "2024-06-05", Amount: shares(10000)},
		{Disclosure: later, Class: equity.AShare, Stage: equity.Postponed, Planned: "2024-06-10", Amount: shares(10000)},
		{Disclosure: actual, Class: equity.AShare, Stage: equity.Implemented, Actual: "2024-06-10", Amount: shares(10000)},
	}
	changes := []equity.CapitalChange{
		{Disclosure: notice("balance", "start", "", "2024-06-01"), Class: equity.AShare, Scope: equity.Unrestricted,
			Mode: equity.Snapshot, Effective: "2024-05-31", Through: "2024-06-30", Reason: "月末股本结构",
			ShareCounts: equity.ShareCounts{Total: shares(100000), ClassTotal: shares(100000), Circulating: shares(80000), Restricted: shares(20000)}},
		// 本批次首次披露净变动，股本的版本链独立于解禁计划。
		{Disclosure: notice("block", "confirmed", "", "2024-06-11"), Class: equity.AShare, Scope: equity.Unrestricted, Mode: equity.Delta, Effective: "2024-06-10", Reason: "解禁后另有锁定",
			ShareCounts: equity.ShareCounts{Total: shares(0), ClassTotal: shares(0), Circulating: shares(7500), Restricted: shares(-7500)}},
	}
	book, err := equity.NewCapitalBook("own-shares", changes, unlocks)
	if err != nil {
		log.Fatal(err)
	}
	// 本例完全使用自建资料。服务器定时查询须分别确认两个端点的使用权。
	const use = guanchao.Server | guanchao.Scheduled
	client := guanchao.NewClient(guanchao.WithEnvironment(use))
	if err := book.RegisterSharesFor(client, use); err != nil {
		log.Fatal(err)
	}
	if err := book.RegisterUnlocksFor(client, use); err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	source := guanchao.Selection{Source: "own-shares", Method: model.MethodCustom}
	asOf := time.Date(2024, time.June, 12, 8, 0, 0, 0, time.UTC)
	q := equity.UnlockQuery{ID: id, Class: equity.AShare, AsOf: asOf, Dates: model.DateRange{Start: "2024-06-01", End: "2024-06-30"}}
	for _, v := range []equity.UnlockView{equity.InitialSchedule, equity.CurrentSchedule, equity.ActualUnlocks} {
		q.View, q.AsOf = v, asOf
		if v == equity.CurrentSchedule {
			q.AsOf = time.Date(2024, time.June, 6, 8, 0, 0, 0, time.UTC)
		}
		result, err := guanchao.Query(ctx, client, equity.UnlockEndpoint(), source, q)
		if err != nil {
			log.Fatal(err)
		}
		for _, r := range result.Records {
			fmt.Println(v, r.Value.Date, r.Value.Amount.Number)
		}
	}
	for _, day := range []model.Date{"2024-06-05", "2024-06-10"} {
		q := equity.ShareQuery{ID: id, Class: equity.AShare, Scope: equity.Unrestricted, Date: day, AsOf: asOf}
		result, err := guanchao.Query(ctx, client, equity.ShareEndpoint(), source, q)
		if err != nil {
			log.Fatal(err)
		}
		for _, r := range result.Records {
			s := r.Value
			fmt.Println(s.Date, s.Total.Number, s.Circulating.Number, s.Restricted.Number, s.Evidence[len(s.Evidence)-1].Reference)
		}
	}
}
