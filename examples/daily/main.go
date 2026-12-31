// 使用两种合成字段布局对照未复权日线。示例不联网，金额和日期不代表真实交易。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
)

var id = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}

// 第一份表按交易日索引，以货币主单位和股数保存十进制字符串。
func archive() (*stock.DailySource, error) {
	quotes := map[model.Date][6]string{
		"2000-01-31": {"12.00", "12.40", "11.90", "12.30", "200", "2440"},
		"2000-02-01": {"12.30", "12.80", "12.20", "12.50", "400", "5000"},
	}
	s := stock.DailySeries{ID: id, Dates: model.DateRange{Start: "2000-01-31", End: "2000-02-01"}}
	for day, raw := range quotes {
		var fields [6]model.Value
		for i, v := range raw {
			unit, currency := model.UnitCurrency, model.CurrencyCNY
			if i == 4 {
				unit, currency = model.UnitShare, ""
			}
			n, err := model.ParseValue(v, unit, currency)
			if err != nil {
				return nil, err
			}
			fields[i] = n
		}
		s.Rows = append(s.Rows, stock.DailyInput{ID: s.ID, Date: day, Version: "archive-v1", Basis: stock.Unadjusted, Status: stock.Final,
			Open: fields[0], High: fields[1], Low: fields[2], Close: fields[3], Volume: fields[4], Amount: fields[5]})
	}
	received, err := model.ParseInstant("2000-02-02T18:00:00+08:00")
	if err != nil {
		return nil, err
	}
	return stock.NewCollectedDailySource("example-archive", received, s)
}

// 第二份表倒序保存，金额、价格均按分存储，这个合成品种的规格为每手 200 股。
type centsRow struct {
	day                                 model.Date
	close, open, low, high, cents, lots int64
}

type centsProvider []centsRow

func money(cents int64) model.Value {
	n := model.DecimalFromInt(cents)
	return model.Value{Number: &n, Unit: model.UnitCent, Currency: model.CurrencyCNY}
}

func (p centsProvider) FetchPage(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
	var page guanchao.Page[stock.DailyInput]
	if cursor != "" {
		return page, model.ErrInvalidRequest
	}
	received, err := model.ParseInstant("2000-02-02T19:00:00+08:00")
	if err != nil {
		return page, err
	}
	page.Result.Meta = model.Provenance{Collected: &received, Source: "example-cents", Method: model.MethodCustom, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Coverage: model.Coverage{Market: id.Market, Dates: &q.Dates}}
	if q.ID != id {
		page.Result.Completeness = model.NotCovered
		return page, nil
	}
	for _, row := range p {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[stock.DailyInput]{}, err
		}
		if !q.Dates.Contains(row.day) {
			continue
		}
		lots := model.DecimalFromInt(row.lots)
		v := stock.DailyInput{ID: id, Date: row.day, Version: "cents-v1", Basis: stock.Unadjusted, Status: stock.Final,
			Open: money(row.open), High: money(row.high), Low: money(row.low), Close: money(row.close),
			Volume: model.Value{Number: &lots, Unit: model.UnitLot}, Amount: money(row.cents),
			Lot: &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(200)}}
		page.Result.Records = append(page.Result.Records, model.Record[stock.DailyInput]{Value: v})
	}
	page.Result.Completeness = model.Complete
	return page, nil
}

// 这里声明两份合成表口径相同，不声明它们来自独立上游。
func compare(q stock.DailyRequest, a, b stock.DailyResult) error {
	info := calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Dates: q.Dates,
		Source: "example-days", Method: model.MethodCustom, Origin: model.OriginRaw}
	var days []calendar.Day
	for _, d := range q.Expected {
		days = append(days, calendar.Day{Date: d, Status: calendar.Open, Version: "example-v1",
			Published: model.Publication{Day: "2000-01-01", Zone: info.Zone}})
	}
	cal, err := calendar.New(info, days)
	if err != nil {
		return err
	}
	// AsOf 仅限定日历版本，两张表在此后收到，不能作为此时已知的行情。
	req := reconcile.Request{ID: id, Dates: q.Dates, Calendar: cal, AsOf: time.Date(2000, 2, 2, 1, 0, 0, 0, time.UTC)}
	terms := reconcile.Terms{Prices: reconcile.SameScope, Trading: reconcile.SameScope, Reference: "sample-definition"}
	report, err := reconcile.DailyPairs(req, a, b, terms)
	if err != nil {
		return err
	}
	fmt.Println("同口径相等字段", report.Equal, "已证独立来源", report.Independent)
	return nil
}

func run() error {
	ctx := context.Background()
	c := guanchao.NewClient()
	s, err := archive()
	if err != nil {
		return err
	}
	if err := s.Register(c); err != nil {
		return err
	}
	q := stock.DailyRequest{ID: id, Dates: model.DateRange{Start: "2000-01-31", End: "2000-02-01"}, Expected: []model.Date{"2000-01-31", "2000-02-01"}}
	p := centsProvider{
		{"2000-02-01", 1250, 1230, 1220, 1280, 500000, 2},
		{"2000-01-31", 1230, 1200, 1190, 1240, 244000, 1},
		{"2000-01-31", 1230, 1200, 1190, 1240, 244000, 1},
	}
	scope := guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "day", Dates: &q.Dates}
	if err := guanchao.Register(c, stock.DailyEndpoint(), "example-cents", model.MethodCustom, []guanchao.Scope{scope}, p); err != nil {
		return err
	}
	a, err := stock.QueryDaily(ctx, c, guanchao.Selection{Source: "example-archive", Method: model.MethodCustom}, q)
	if err != nil {
		return err
	}
	b, err := stock.QueryDaily(ctx, c, guanchao.Selection{Source: "example-cents", Method: model.MethodCustom}, q)
	if err != nil {
		return err
	}
	if len(a.Result.Records) != len(q.Expected) || len(b.Result.Records) != len(q.Expected) {
		return errors.New("记录数量不符")
	}
	if err := compare(q, a, b); err != nil {
		return err
	}
	for i, row := range a.Result.Records {
		v := row.Value
		if v.Status != stock.Final || b.Result.Records[i].Value.Status != stock.Final {
			return errors.New("合成示例要求两边均已定稿")
		}
		fmt.Println(v.ID.Code, v.Date, v.Close.Normalized.Number, v.Volume.Normalized.Number, v.Amount.Normalized.Number, v.Amount.Normalized.Currency)
	}
	fmt.Println("重复", len(b.Duplicates), "冲突", len(b.Conflicts), "缺日", len(b.Gaps))
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
