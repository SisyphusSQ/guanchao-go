// 使用合成的交易日、日线、渠道报告和正式公告演示四个独立的查询结果。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/signal"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	ctx := context.Background()
	id := signal.MoveStock{ID: "demo-a", Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}}
	span := model.DateRange{Start: "2026-07-06", End: "2026-07-08"}
	q := signal.MoveQuery{Stock: id, Dates: model.DateRange{Start: span.End, End: span.End}, AsOf: time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)}
	pub := origin("calendar", "2026-06-30").Published
	var days []calendar.Day
	var rows []signal.MoveDay
	previous := number(100)
	for i, closePrice := range []int64{106, 113, 120} {
		day := must(span.Start.AddDays(i))
		days = append(days, calendar.Day{Date: day, Status: calendar.Open, Version: "1", Published: pub})
		closeValue := model.Value{Number: number(closePrice), Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
		rows = append(rows, signal.MoveDay{
			StockID: id.ID, Bar: stock.DailyBar{
				ID: id.Instrument, Date: day, Basis: stock.Unadjusted, Status: stock.Final,
				Close: model.Conversion{Normalized: closeValue},
			},
			Basis: signal.MoveBasis{
				Origin: origin(string(day), day), Board: signal.MoveMain, Trading: signal.MoveLimited,
				NormalSince: span.Start, SevereSince: span.Start, Previous: previous,
				Benchmark: "深证A股指数", IndexPrevious: number(1000), IndexClose: number(1000),
			},
		})
		previous = closeValue.Number
	}
	cal := must(calendar.New(calendar.Info{
		Source: "demo", Method: model.MethodCustom, Origin: model.OriginRaw, Market: "CN", Venue: "XSHE", Zone: "Asia/Shanghai", Dates: span,
	}, days))
	history := must(security.NewHistory("demo", []security.Timeline{{
		ID: id.ID, Scope: security.Scope{Market: "CN", Venue: "XSHE", Asset: "stock"},
		Listings: []security.Period[security.Listing]{{Key: "listed", Dates: span, Published: pub, Value: security.Listed}},
		Risks:    []security.Period[security.Risk]{{Key: "risk", Dates: span, Published: pub, Value: security.NoWarning}},
	}}))
	series := signal.MoveSeries{Calendar: cal, History: history, Days: rows}
	local := must(series.Evaluate(ctx, q))
	for _, i := range local.Count.Rows {
		d := local.Details[i]
		fmt.Printf("%s 本地命中 %s，偏离 %s 个百分点，窗口 %s 至 %s\n",
			d.Day, d.Rule.Condition, d.Deviation, d.Window.Start, d.Window.End)
	}
	fmt.Printf("本地确认 %d 项，资料不足 %d 项\n", local.Count.Confirmed, local.Count.Unknown)

	// 渠道原报的重复副本不重复计数。汇总只与同一渠道的明细核对。
	e := signal.MoveEvent{
		Stock: id, Day: span.End, Window: &span, Label: "合成分类", Origin: origin("event", span.End),
		ID: signal.MoveIdentity{Rule: "demo-rule", Version: "1", EventID: "01"},
	}
	source := signal.MoveSource{
		Namespace: "demo", Events: []signal.MoveEvent{e, e},
		Totals: []signal.MoveTotal{{Stock: id, Dates: q.Dates, Count: 1, Origin: origin("summary", span.End)}},
	}
	raw := must(source.Lookup(ctx, q))
	fmt.Printf("来源明细去重后 %d 项，原报 %d 项\n", raw.Count.Confirmed, raw.Reported.Count)

	// 名单只读独立公告。解除生效当天不再计入。
	list := signal.WatchList{{
		Stock: id, Kind: signal.WatchPriority, Origin: origin("notice", "2026-07-06"), Effective: "2026-07-07", Through: "2026-07-15",
		Release: &signal.WatchRelease{Origin: origin("release", "2026-07-08"), Effective: "2026-07-09"},
	}}
	for _, d := range []model.Date{span.End, "2026-07-09"} {
		watch := must(list.Lookup(ctx, signal.WatchQuery{Stock: &id, Kind: signal.WatchPriority, Day: d, AsOf: q.AsOf}))
		fmt.Printf("%s 名单状态 %s\n", d, watch.Details[0].Status)
	}
}

func origin(key string, day model.Date) content.Origin {
	return content.Origin{
		ID: content.ID{Namespace: "demo", Value: key, Version: "1"}, Publisher: "合成样本",
		Published: model.Publication{Day: day, Zone: "Asia/Shanghai"},
	}
}

func number(n int64) *model.Decimal {
	v := model.DecimalFromInt(n)
	return &v
}

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}
