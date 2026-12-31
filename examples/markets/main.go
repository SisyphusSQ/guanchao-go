// 从自编 CSV 对照同一证券的两份报价和一条异市同码记录。没有真实报价或汇率。
package main

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const csvData = `source,raw_code,market,venue,code,zone,trade_day,at,published,available,price,unit,currency
alpha,001234.SZ,CN,XSHE,001234,Asia/Shanghai,2024-04-02,2024-04-02T01:45:00Z,2024-04-02T01:45:01Z,2024-04-02T01:45:02Z,1230,cent,CNY
beta,SZ001234,CN,XSHE,001234,Asia/Shanghai,2024-04-02,2024-04-02T09:45:00+08:00,2024-04-02T09:45:01+08:00,2024-04-02T09:45:03+08:00,12.30,currency,CNY
beta,001234.N,US,XNYS,001234,America/New_York,2024-04-01,2024-04-01T19:45:00Z,2024-04-01T19:45:01Z,2024-04-01T19:45:03Z,12.30,currency,USD
`

func run() error {
	data, err := table.Read(strings.NewReader(csvData), table.Options{Format: table.CSV,
		Columns: []table.Column{
			{Name: "source", Kind: table.Text}, {Name: "raw_code", Kind: table.Text},
			{Name: "market", Kind: table.Text}, {Name: "venue", Kind: table.Text}, {Name: "code", Kind: table.Text},
			{Name: "zone", Kind: table.Text}, {Name: "trade_day", Kind: table.Date}, {Name: "at", Kind: table.Text},
			{Name: "published", Kind: table.Text}, {Name: "available", Kind: table.Text},
			{Name: "price", Kind: table.Number}, {Name: "unit", Kind: table.Text}, {Name: "currency", Kind: table.Text},
		},
	})
	if err != nil {
		return err
	}
	cutoff := time.Date(2024, 4, 2, 1, 45, 2, 0, time.UTC)
	for _, row := range data.Rows {
		fields := make(map[string]string, len(data.Header))
		for i, name := range data.Header {
			fields[name] = row.Cells[i].Text
		}
		if err := show(fields, cutoff); err != nil {
			return err
		}
	}
	return nil
}

func show(f map[string]string, cutoff time.Time) error {
	// 规范代码来自已核对的列，不从供应商原码推断场所。
	id, err := guanchao.NewInstrumentID(model.Market(f["market"]), model.Venue(f["venue"]), model.AssetStock, f["code"])
	if err != nil {
		return err
	}
	at, err := model.ParseInstant(f["at"])
	if err != nil {
		return err
	}
	when := model.TradingTime{At: at, Zone: f["zone"], TradingDay: model.Date(f["trade_day"])}
	if err := when.TradingDay.Validate(); err != nil {
		return err
	}
	local, err := when.LocalDate()
	if err != nil {
		return err
	}
	published, err := model.ParseInstant(f["published"])
	if err != nil {
		return err
	}
	available, err := model.ParseInstant(f["available"])
	if err != nil {
		return err
	}
	v := model.VersionTimes{Effective: when.TradingDay, Published: model.Publication{At: &published}}
	ok, err := v.AvailableAt(cutoff, model.Publication{At: &available})
	if err != nil {
		return err
	}
	if !ok {
		fmt.Println(f["source"], f["raw_code"], "截止时尚不可用")
		return nil
	}
	price, err := model.ParseValue(f["price"], model.Unit(f["unit"]), model.Currency(f["currency"]))
	if err != nil {
		return err
	}
	if price.Number == nil {
		return model.ErrInvalidValue
	}
	c, err := price.Convert(model.UnitCurrency, nil)
	if err != nil {
		return err
	}
	fmt.Println(f["source"], f["raw_code"], id.Market, id.Venue, id.Code, when.TradingDay, when.Zone, local,
		c.Source.Number, c.Source.Unit, "→", c.Normalized.Number, c.Normalized.Currency)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
