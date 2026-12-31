// 演示自有合成公告的时点回放、除权日筛选和独立到账日期。
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func run() error {
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}
	ten := model.DecimalFromInt(10)
	cash, err := model.ParseValue("2.50", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}
	shares, err := model.ParseValue("3", model.UnitShare, "")
	if err != nil {
		return err
	}
	dividend := equity.Action{Kind: equity.CashDividend, Base: &ten, Amount: cash, Tax: equity.Gross}
	stock := equity.Action{Kind: equity.BonusShares, Base: &ten, Amount: shares}
	initial := equity.Plan{
		Disclosure: equity.Disclosure{ID: id, PlanID: "annual", Version: "first", Reference: "notice-01",
			Published: model.Publication{Day: "2024-04-30", Zone: "Asia/Shanghai"}},
		Stage: equity.Proposed, Actions: []equity.Action{dividend},
	}
	dividend.Dates = equity.Dates{Record: "2024-05-20", Ex: "2024-05-21", Effective: "2024-05-21"}
	dividend.Planned.Credit = "2024-05-24"
	stock.Dates = dividend.Dates
	stock.Dates.Listing = "2024-05-22"
	final := equity.Plan{
		Disclosure: equity.Disclosure{ID: id, PlanID: "annual", Version: "final", Replaces: "first", Reference: "notice-02",
			Published: model.Publication{Day: "2024-05-15", Zone: "Asia/Shanghai"}},
		Stage: equity.Implemented, Actions: []equity.Action{dividend, stock},
	}
	paid, err := model.ParseInstant("2024-05-27T18:00:00+08:00")
	if err != nil {
		return err
	}
	dividend.Dates.Credit = "2024-05-27"
	confirmed := equity.Plan{
		Disclosure: equity.Disclosure{ID: id, PlanID: "annual", Version: "confirmed", Replaces: "final", Reference: "notice-03",
			Published: model.Publication{At: &paid}},
		Stage: equity.Implemented, Actions: []equity.Action{dividend, stock},
	}
	book, err := equity.NewBook("my-notices", []equity.Plan{initial, final, confirmed})
	if err != nil {
		return err
	}
	// 这组自编资料允许在本人服务器定时离线回放。真实资料需分别核对授权。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := book.RegisterPlansFor(c, env); err != nil {
		return err
	}
	if err := book.RegisterEventsFor(c, env); err != nil {
		return err
	}
	ctx := context.Background()
	sel := guanchao.Selection{Source: "my-notices", Method: model.MethodCustom}
	asOf, err := model.ParseInstant("2024-05-21T15:00:00+08:00")
	if err != nil {
		return err
	}
	history, err := guanchao.Query(ctx, c, equity.PlanEndpoint(), sel, equity.PlanQuery{ID: id, History: true, AsOf: asOf.Time()})
	if err != nil {
		return err
	}
	for _, r := range history.Records {
		fmt.Println(r.Value.PlanID, r.Value.Version, r.Value.Stage)
	}

	q := equity.EventQuery{ID: id, AsOf: asOf.Time(), Dates: model.DateRange{Start: "2024-05-01", End: "2024-05-31"}, By: equity.ExDate}
	events, err := guanchao.Query(ctx, c, equity.EventEndpoint(), sel, q)
	if err != nil {
		return err
	}
	for _, row := range events.Records {
		e := row.Value
		per, err := model.FromRat(e.PerShare, 2, model.RoundExact)
		if err != nil {
			return err
		}
		fmt.Println(e.Date, e.Action.Kind, e.Action.Amount.Number, "/", e.Action.Base, "=", per)
	}

	q.AsOf, q.By, q.Kinds = paid.Time(), equity.CreditDate, []equity.Kind{equity.CashDividend}
	credits, err := guanchao.Query(ctx, c, equity.EventEndpoint(), sel, q)
	if err != nil {
		return err
	}
	for _, row := range credits.Records {
		e := row.Value
		fmt.Println(e.Reference, "planned", e.Action.Planned.Credit, "credited", e.Date)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
