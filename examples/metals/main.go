// 运行 go run ./examples/metals。手数与行情全部自制，交易和交割单位参照公开规格。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const quotes = `合约代码,场次时刻,状态,币种,报价重量,开盘价,最高价,最低价,收盘价,结算价,成交量,成交单位,成交额(元)
Ag9999,2024-06-14T16:01:00Z,成交,CNY,千克,7490,7501,7489,7500,,2,手,225000
Ag(T+D),2024-06-15T00:01:00+08:00,成交,CNY,千克,7510,7521,7509,7520,,2,手,15040`

func silverCatalog(date model.Date) (*derivative.Catalog, error) {
	published := model.Publication{Day: "2024-01-10", Zone: "Asia/Shanghai"}
	valid := model.DateRange{Start: date, End: date}
	start, err := model.ParseInstant("2024-06-14T20:00:00+08:00")
	if err != nil {
		return nil, err
	}
	end, err := model.ParseInstant("2024-06-15T02:30:00+08:00")
	if err != nil {
		return nil, err
	}
	night := calendar.Session{Kind: derivative.Night, Period: model.TimeRange{Start: start.Time(), End: end.Time()}}
	schedule := derivative.Schedule{Market: model.MarketCN, Venue: model.VenueSGE, Asset: model.AssetMetal, Product: "Ag", Zone: published.Zone, Dates: valid,
		Days: []derivative.SessionDay{{Day: calendar.Day{Date: date, Status: calendar.Open, Version: "demo", Published: published, Sessions: []calendar.Session{night}}}}}
	data := derivative.Data{Schedules: []derivative.Schedule{schedule}}
	purity, err := model.ParseDecimal("99.99")
	if err != nil {
		return nil, err
	}
	for _, row := range []struct {
		code, alias string
		kind        derivative.Kind
		trade       derivative.MetalTrade
		kg          int64
		delivery    string
	}{
		{"Ag99.99", "Ag9999", derivative.Spot, derivative.PromptSpot, 15, "实物 T+2"},
		{"Ag(T+D)", "Ag（T+D）", derivative.Deferred, derivative.DeferredDelivery, 1, "申报配对当日实物交割"},
	} {
		id := model.InstrumentID{Market: schedule.Market, Venue: schedule.Venue, Asset: schedule.Asset, Code: row.code}
		key := derivative.Key{ID: id, Kind: row.kind, Product: schedule.Product}
		data.Contracts = append(data.Contracts, derivative.Contract{Key: key, Aliases: []string{row.alias}, Published: published, Reference: "demo-directory"})
		bar := derivative.MetalBarSpec{Weight: model.DecimalFromInt(15), Unit: derivative.Kilogram, MinPurity: purity}
		data.Rules = append(data.Rules, derivative.Rule{Key: key, Valid: valid, Published: published, Version: "demo", Reference: "demo-rule",
			PriceUnit: "元/千克", Currency: model.CurrencyCNY, Tick: model.DecimalFromInt(1),
			Multiplier: model.DecimalFromInt(row.kg), MultiplierUnit: "千克/手", Settlement: row.delivery,
			Metal: &derivative.MetalTerms{Metal: derivative.Silver, Trade: row.trade, MinPurity: purity, Delivery: []derivative.MetalBarSpec{bar}}})
	}
	return derivative.NewCatalog("own-catalog", data)
}

func run() error {
	ctx := context.Background()
	const date model.Date = "2024-06-17"
	catalog, err := silverCatalog(date)
	if err != nil {
		return err
	}
	at, err := model.ParseInstant("2024-06-15T02:35:00+08:00")
	if err != nil {
		return err
	}
	report := derivative.MetalReport{Date: date, Session: derivative.MetalNight, Version: "v1", Reference: "demo-quotes",
		Published: model.Publication{At: &at}, VolumeBasis: derivative.DoubleSided}
	file := derivative.MetalFile{MetalReport: report, Reader: strings.NewReader(quotes), Options: table.Options{Format: table.CSV}}
	b, err := derivative.ReadMetals(ctx, "own-files", catalog, file)
	if err != nil {
		return err
	}
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := b.RegisterHistoryFor(client, env); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "own-files", Method: model.MethodFile}
	var bars []derivative.MetalBar
	for _, q := range []derivative.MetalQuery{{Code: "Ag99.99", Kind: derivative.Spot}, {Code: "Ag（T+D）", Kind: derivative.Deferred}} {
		q.Session, q.AsOf, q.Dates = report.Session, at.Time(), model.DateRange{Start: date, End: date}
		r, err := guanchao.Query(ctx, client, derivative.MetalHistoryEndpoint(), sel, q)
		if err != nil {
			return err
		}
		v := r.Records[0].Value
		bars = append(bars, v)
		quote := v.Quote
		local, err := quote.Time.LocalDate()
		if err != nil {
			return err
		}
		fmt.Println(v.Spec.ID.Code, "自然日", local, "交易日", v.Date, "收盘", quote.Prices.Close, v.Spec.Rule.PriceUnit,
			"每克", quote.PerGram.Close, "成交", quote.Volume, quote.VolumeUnit, "合", quote.Grams, "克")
	}
	if _, err := bars[1].CloseDifference(bars[0]); !errors.Is(err, derivative.ErrMetalBasis) {
		return fmt.Errorf("unexpected cross-contract comparison: %v", err)
	}
	fmt.Println("白银即期和延期保持独立")
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
