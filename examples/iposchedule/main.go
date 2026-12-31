// 演示合成发行公告的两个独立版本链，无联网或申购操作。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func disclosure(day model.Date) model.Publication {
	return model.Publication{Day: day, Zone: "Asia/Shanghai"}
}

func run(ctx context.Context) error {
	s := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock}
	dates := model.DateRange{Start: "2025-03-01", End: "2025-03-31"}
	span := security.IPOCoverage{Scope: s, Zone: "Asia/Shanghai", Dates: dates, Published: disclosure("2025-02-28")}
	id := model.InstrumentID{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Code: "688555"}
	plan := security.IPOEvent{Scope: s, ID: "issuer", Offering: "round-1", Field: security.ListingDate, Kind: security.IPOPlan,
		Day: "2025-03-10", Published: disclosure("2025-03-03"), Reference: "plan", Instrument: &id}
	delay := plan
	change := disclosure("2025-03-06")
	delay.Kind, delay.Revised, delay.Reference = security.IPOPostponed, &change, "defer"
	next := plan
	revised := disclosure("2025-03-11")
	next.Day, next.Revised, next.Reference = "2025-03-14", &revised, "revised"
	actual := next
	actual.Kind, actual.Published, actual.Revised, actual.Reference = security.IPOActual, disclosure("2025-03-14"), nil, "listed"
	subscription := security.IPOEvent{Scope: s, ID: plan.ID, Offering: plan.Offering, Field: security.Subscription,
		Kind: security.IPOActual, Day: "2025-03-04", Published: disclosure("2025-03-05"), Reference: "subscribed",
		IssueCode: "example-issue", SubscriptionCode: "787555", Instrument: &id}
	c, err := security.NewIPOCalendar("example-filings", []security.IPOCoverage{span}, []security.IPOEvent{plan, delay, next, actual, subscription})
	if err != nil {
		return err
	}
	for _, d := range []int{4, 7, 12, 14, 15} {
		cutoff := time.Date(2025, 3, d, 0, 0, 0, 0, time.UTC)
		q := security.IPOQuery{Market: s.Market, Venue: s.Venue, ID: plan.ID, Dates: dates, AsOf: cutoff}
		r, err := c.Lookup(ctx, q)
		// 场所缺报可以与字段冲突并存，不能仅凭 ErrNotCovered 略过其他原因。
		if err != nil && !errors.Is(err, model.ErrPartial) {
			return err
		}
		fmt.Println(cutoff.Format(time.DateOnly), r.Completeness)
		for _, failure := range r.Failures {
			switch {
			case errors.Is(failure.Err, model.ErrTimeUncertain):
				fmt.Println("披露时点不明，暂不确认结果")
			case !errors.Is(failure.Err, model.ErrNotCovered):
				return failure.Err
			}
		}
		for _, item := range r.Records {
			v := item.Value
			fmt.Println(v.Instrument.Code, v.Field, v.Kind, v.Day, v.OriginalDay, v.SubscriptionCode)
		}
	}
	return nil
}
func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
