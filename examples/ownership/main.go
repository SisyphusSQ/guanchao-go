// 使用合成公告演示计划与执行分离、增减持核对以及同合同部分解押。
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

func shares(n int64) *model.Value {
	v := model.DecimalFromInt(n)
	return &model.Value{Number: &v, Unit: model.UnitShare}
}

func run() error {
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}
	notice := func(plan, key string, day, published model.Date) equity.Notice {
		return equity.Notice{
			Disclosure: equity.Disclosure{ID: id, PlanID: plan, Version: "v1", Reference: "sample-" + key,
				Published: model.Publication{Day: published, Zone: "Asia/Shanghai"}},
			RecordID: key, Cutoff: day,
		}
	}
	ceiling, err := model.ParseValue("12.50", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}
	holder := equity.Holder{ID: "holder-a"}
	data := equity.OwnershipData{
		Buybacks: []equity.Buyback{
			{Trade: equity.Trade{Notice: notice("buyback", "terms", "", "2024-04-01"), Stage: equity.Approved,
				Limits: &equity.TradeLimits{Price: equity.Bounds{Upper: &ceiling}, Deadline: "2024-09-30"}}},
			{Trade: equity.Trade{Notice: notice("buyback", "apr", "2024-04-30", "2024-05-06"), Stage: equity.InProgress,
				Cumulative: &equity.Execution{Shares: shares(1000)}}},
			{Trade: equity.Trade{Notice: notice("buyback", "may", "2024-05-31", "2024-06-04"), Stage: equity.Finished,
				Current: &equity.Execution{Shares: shares(50)}, Cumulative: &equity.Execution{Shares: shares(1400)}}},
		},
		Holdings: []equity.HoldingChange{
			{Trade: equity.Trade{Notice: notice("change", "sale", "2024-05-28", "2024-05-29"), Stage: equity.Implemented,
				Current: &equity.Execution{Shares: shares(200)}},
				Holder: holder, Direction: equity.Decrease, Before: equity.Position{Shares: shares(5000)}, After: equity.Position{Shares: shares(4800)}},
		},
		Pledges: []equity.Pledge{
			{Notice: notice("contract", "open", "2024-05-08", "2024-05-09"), Holder: holder, Action: equity.PledgeOpened, Movement: shares(1500)},
			{Notice: notice("contract", "release", "2024-05-23", "2024-05-24"), Holder: holder, Action: equity.PledgeReleased,
				Previous: "open", Movement: shares(400), Balance: &equity.PledgeBalance{Scope: equity.HolderPledges, Shares: shares(2100)}},
		},
	}
	book, err := equity.NewOwnershipBook("my-notices", data)
	if err != nil {
		return err
	}
	ctx := context.Background()
	c := guanchao.NewClient()
	if err := book.RegisterBuybacks(c); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "my-notices", Method: model.MethodCustom}
	q := equity.OwnershipQuery{ID: id, AsOf: time.Date(2024, 6, 5, 0, 0, 0, 0, time.UTC),
		Dates: model.DateRange{Start: "2024-04-01", End: "2024-05-31"}, View: equity.PlanNotices}
	plans, err := guanchao.Query(ctx, c, equity.BuybackEndpoint(), sel, q)
	if err != nil {
		return err
	}
	for _, r := range plans.Records {
		fmt.Println("计划限价", r.Value.Limits.Price.Upper.Number, "元/股")
	}

	q.View = equity.Executions
	reports, err := guanchao.Query(ctx, c, equity.BuybackEndpoint(), sel, q)
	if err != nil {
		return err
	}
	for _, r := range reports.Records {
		v := r.Value
		fmt.Println(v.Cutoff, "累计", v.Cumulative.Shares.Number, "股")
		if v.Change != nil {
			fmt.Println("自上期增加", v.Change.Shares.Number, "股，本次成交", v.Current.Shares.Number, "股")
		}
	}

	q.HolderID = holder.ID
	holdings, err := book.Holdings(ctx, q)
	if err != nil {
		return err
	}
	for _, r := range holdings.Records {
		fmt.Println("减持后持有", r.Value.After.Shares.Number, "股")
	}
	pledges, err := book.Pledges(ctx, q)
	if err != nil {
		return err
	}
	for _, r := range pledges.Records {
		p := r.Value
		if p.Action == equity.PledgeReleased {
			fmt.Println("解除", p.Movement.Number, "股，合同剩余", p.ContractShares.Number, "股，股东共质押", p.Balance.Shares.Number, "股")
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
