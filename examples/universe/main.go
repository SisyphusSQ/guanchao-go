// 用自制资料回放上市延期和实际上市后的股票池。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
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
	const zone = "Asia/Shanghai"
	s := security.Scope{Market: "CN", Venue: "XSHE", Asset: "stock"}
	span := model.DateRange{Start: "2024-03-04", End: "2024-03-05"}
	original := model.Publication{Day: "2024-02-28", Zone: zone}
	change := model.Publication{Day: "2024-03-01", Zone: zone}
	confirmed := model.Publication{Day: span.End, Zone: zone}
	plan := security.IPOEvent{Scope: s, ID: "demo", Offering: "first", Field: security.ListingDate,
		Kind: security.IPOPlan, Day: span.Start, Published: original}
	delayed := plan
	delayed.Day, delayed.Revised = span.End, &change
	actual := plan
	actual.Kind, actual.Day, actual.Published = security.IPOActual, span.End, confirmed
	ipo := must(security.NewIPOCalendar("demo-ipo", []security.IPOCoverage{{
		Scope: s, Zone: zone, Dates: span, Published: original, Complete: true,
	}}, []security.IPOEvent{plan, delayed, actual}))
	for _, date := range []string{"2024-02-29", "2024-03-04", "2024-03-06"} {
		cutoff := must(time.Parse(time.DateOnly, date))
		rows := must(ipo.Lookup(ctx, security.IPOQuery{Market: s.Market, Venue: s.Venue, Dates: span, AsOf: cutoff}))
		for _, r := range rows.Records {
			e := r.Value
			fmt.Print("截至 ", date, " ", e.Kind, " ", e.Day)
			if e.OriginalDay != "" {
				fmt.Print(" 原日 ", e.OriginalDay)
			}
			fmt.Println()
		}
	}

	// 实际上市阶段和未停牌情况需要各自的证据，不能从预计上市日推断。
	dir := must(security.NewDirectory("demo-snapshots", []security.Snapshot{{
		Scope: s, Dates: span, Published: original, Complete: true, Entries: []security.Entry{{
			ID: plan.ID, Instrument: model.InstrumentID{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Code: "000078"},
		}},
	}}, s))
	cal := must(calendar.New(calendar.Info{Market: s.Market, Venue: s.Venue, Zone: zone, Dates: span,
		Source: "demo-days", Method: model.MethodCustom, Origin: model.OriginRaw}, []calendar.Day{
		{Date: span.Start, Status: calendar.Open, Published: original},
		{Date: span.End, Status: calendar.Open, Published: original},
	}))
	before := model.DateRange{Start: span.Start, End: span.Start}
	after := model.DateRange{Start: span.End, End: span.End}
	history := must(security.NewHistory("demo-history", []security.Timeline{{
		Scope: s, ID: plan.ID, Listings: []security.Period[security.Listing]{
			{Key: "before", Value: security.BeforeListing, Dates: before, Published: change},
			{Key: "listed", Value: security.Listed, Dates: after, Published: confirmed},
		},
	}}))
	halts := must(security.NewHalts("demo-halts", cal, history, []security.HaltTimeline{{
		Scope: s, ID: plan.ID, Periods: []security.Period[security.Halt]{
			{Key: "clear", Value: security.Halt{Status: security.NoHalt}, Dates: after, Published: confirmed},
		},
	}}))
	pool := must(security.NewUniverse("demo-pool", dir, halts))
	for _, d := range []model.Date{span.Start, span.End} {
		result := must(pool.Lookup(ctx, security.UniverseQuery{Market: s.Market, Day: d, AsOf: time.Date(2024, 3, 6, 0, 0, 0, 0, time.UTC)}))
		for _, r := range result.Records {
			fmt.Println(d, r.Value.ID, r.Value.Listed.Status, r.Value.Tradable.Status, r.Value.Tradable.Reason)
		}
	}
}
