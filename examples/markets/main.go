// 读取两条自编的跨市场记录，演示同码、不同交易日与币种。没有真实报价或汇率。
package main

import (
	"fmt"
	"log"
	"strings"
	_ "time/tzdata"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/table"
)

const csvData = `market,venue,code,zone,trade_day,at,price,currency
CN,XSHE,001234,Asia/Shanghai,2024-04-02,2024-04-02T01:45:00Z,12.30,CNY
US,XNYS,001234,America/New_York,2024-04-01,2024-04-01T19:45:00Z,12.30,USD
`

func run() error {
	data, err := table.Read(strings.NewReader(csvData), table.Options{Format: table.CSV,
		Columns: []table.Column{
			{Name: "market", Kind: table.Text}, {Name: "venue", Kind: table.Text}, {Name: "code", Kind: table.Text},
			{Name: "zone", Kind: table.Text}, {Name: "trade_day", Kind: table.Date}, {Name: "at", Kind: table.Text},
			{Name: "price", Kind: table.Number}, {Name: "currency", Kind: table.Text},
		},
	})
	if err != nil {
		return err
	}
	for _, row := range data.Rows {
		c := row.Cells
		id, err := guanchao.NewInstrumentID(model.Market(c[0].Text), model.Venue(c[1].Text), model.AssetStock, c[2].Text)
		if err != nil {
			return err
		}
		at, err := model.ParseInstant(c[5].Text)
		if err != nil {
			return err
		}
		when := model.TradingTime{At: at, Zone: c[3].Text, TradingDay: model.Date(c[4].Text)}
		if err := when.TradingDay.Validate(); err != nil {
			return err
		}
		local, err := when.LocalDate()
		if err != nil {
			return err
		}
		price, err := model.ParseValue(c[6].Text, model.UnitCurrency, model.Currency(c[7].Text))
		if err != nil {
			return err
		}
		if price.Number == nil {
			return model.ErrInvalidValue
		}
		fmt.Println(id.Market, id.Venue, id.Code, when.TradingDay, when.Zone, local, price.Number, price.Currency)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
