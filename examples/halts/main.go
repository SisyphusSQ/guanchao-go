// 用合成记录比较场所休市、个股停牌、复牌和缺报。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func main() {
	scope := security.Scope{Market: "CN", Venue: "XSHE", Asset: "stock"}
	span := model.DateRange{Start: "2024-05-10", End: "2024-05-14"}
	pub := model.Publication{Day: "2024-05-09", Zone: "Asia/Shanghai"}
	days := []calendar.Day{
		{Date: "2024-05-10", Status: calendar.Open, Published: pub},
		{Date: "2024-05-11", Status: calendar.Weekend, Published: pub},
		{Date: "2024-05-12", Status: calendar.Weekend, Published: pub},
		{Date: "2024-05-13", Status: calendar.Open, Published: pub},
		{Date: "2024-05-14", Status: calendar.Open, Published: pub},
	}
	cal, err := calendar.New(calendar.Info{
		Market: scope.Market, Venue: scope.Venue, Zone: pub.Zone, Dates: span,
		Source: "demo-calendar", Method: model.MethodCustom, Origin: model.OriginRaw,
	}, days)
	if err != nil {
		log.Fatal(err)
	}
	const id security.ID = "sample"
	history, err := security.NewHistory("demo-history", []security.Timeline{{
		Scope: scope, ID: id, Listings: []security.Period[security.Listing]{
			{Key: "listed", Dates: span, Published: pub, Value: security.Listed},
		},
	}})
	if err != nil {
		log.Fatal(err)
	}
	plan := security.Period[security.Halt]{
		Key: "pause", Dates: model.DateRange{Start: "2024-05-10", End: "2024-05-12"}, Published: pub,
		Value: security.Halt{
			Status: security.Halted, Reason: "事项核实",
			Expected: &security.Resumption{Day: "2024-05-13"},
		},
	}
	// 后续确认沿用首次公告及事件键，不把实际复牌日写入旧版。
	confirmed := plan
	confirmed.Revised = &model.Publication{Day: "2024-05-15", Zone: pub.Zone}
	confirmed.Value.Actual = &security.Resumption{Day: "2024-05-13"}
	h, err := security.NewHalts("demo-halts", cal, history, []security.HaltTimeline{{
		Scope: scope, ID: id, Periods: []security.Period[security.Halt]{plan, confirmed},
	}})
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	// 已过预计日，后续确认仍未披露。
	before, err := h.Lookup(ctx, security.HaltQuery{
		Scope: scope, ID: id, Dates: model.DateRange{Start: "2024-05-13", End: "2024-05-13"},
		AsOf: time.Date(2024, 5, 14, 0, 0, 0, 0, time.UTC),
	})
	if !errors.Is(err, model.ErrNotCovered) || len(before.Records) != 1 {
		log.Fatalf("预告回放异常: %v", err)
	}
	fmt.Println("确认前", before.Records[0].Value.Day, before.Records[0].Value.Status)

	r, err := h.Lookup(ctx, security.HaltQuery{
		Scope: scope, ID: id, Dates: span, AsOf: time.Date(2024, 5, 16, 0, 0, 0, 0, time.UTC),
		Reports: map[model.Date]security.QuoteStatus{"2024-05-14": security.QuoteMissing},
	})
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	for _, record := range r.Records {
		day := record.Value
		fmt.Println(day.Day, day.Status, day.Quote)
	}
	for _, gap := range r.Failures {
		fmt.Println(gap.Coverage.Dates.Start, gap.Object, gap.Err)
	}
}
