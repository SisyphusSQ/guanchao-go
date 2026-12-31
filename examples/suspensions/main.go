// 合成资料示范如何先按交易日核实来源裸码，再独立依据公告判断交易状态。
package main

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func run(ctx context.Context) error {
	at, err := model.ParseInstant("2025-03-05T18:30:00+08:00")
	if err != nil {
		return err
	}
	const input = `{"code":200,"data":{"fields":["symbol","tradedate","suspend_type","suspend_timing"],
        "items":[["000011","20250304","S","10:00-10:10"]]}}`
	raw, err := meoz.ReadSuspensions(strings.NewReader(input), meoz.Page{HTTPStatus: 200, Collected: at})
	if err != nil {
		return err
	}
	s := raw.Records[0].Value
	known := model.Publication{At: &at}
	// 示例只在一个已独立确认的深圳股票集合内查找，不按代码段推断场所。
	scope := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock}
	id := model.InstrumentID{Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: "000011"}
	days := model.DateRange{Start: "2025-03-04", End: "2025-03-05"}
	snapshots := []security.Snapshot{{Scope: scope, Dates: days, Published: known, Complete: true,
		Entries: []security.Entry{{ID: "example", Instrument: id}}}}
	directory, err := security.NewDirectory("example-directory", snapshots, scope)
	if err != nil {
		return err
	}
	match, err := directory.Resolve(ctx, security.Query{Market: scope.Market, Asset: scope.Asset, Day: s.Day, Code: s.Symbol, AsOf: at.Time()})
	if err != nil {
		return err
	}
	fmt.Println(match.ID, match.Instrument.Venue, s.Day, *s.Type, *s.Timing)

	// 模拟另行取得的正式记录。精确停牌和复牌均由公告给出，不能把上面的分钟值补秒使用。
	start, err := model.ParseInstant("2025-03-04T10:00:02+08:00")
	if err != nil {
		return err
	}
	resume, err := model.ParseInstant("2025-03-04T10:10:03+08:00")
	if err != nil {
		return err
	}
	cal, err := cn.Plan(scope.Venue)
	if err != nil {
		return err
	}
	listed := security.Period[security.Listing]{Key: "listed", Dates: days, Published: known, Value: security.Listed}
	history, err := security.NewHistory("example-history", []security.Timeline{{Scope: scope, ID: match.ID, Listings: []security.Period[security.Listing]{listed}}})
	if err != nil {
		return err
	}
	day := model.DateRange{Start: "2025-03-04", End: "2025-03-04"}
	event := security.Period[security.Halt]{Key: "notice", Published: known, Dates: day, Reference: "example-01",
		Value: security.Halt{Status: security.Halted, Reason: "盘中临停",
			Interval: &model.TimeRange{Start: start.Time(), End: resume.Time()},
			Actual:   &security.Resumption{Day: day.Start, At: &resume}}}
	h, err := security.NewHalts("example-notices", cal, history, []security.HaltTimeline{{Scope: scope, ID: match.ID, Periods: []security.Period[security.Halt]{event}}})
	if err != nil {
		return err
	}
	q := security.HaltQuery{Scope: scope, ID: match.ID, Dates: day, AsOf: at.Time(), Reports: map[model.Date]security.QuoteStatus{day.Start: security.QuoteMissing}}
	for _, point := range []model.Instant{start, resume} {
		// 传入 UTC 时刻，交易日仍按上海时区指定。AsOf 只决定可见版本。
		q.At = point.Time().UTC()
		r, err := h.Lookup(ctx, q)
		if err != nil {
			return err
		}
		fmt.Println(point, r.Records[0].Value.Status, r.Records[0].Value.Quote)
	}
	return nil
}
func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
