package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/minutecsv"
)

// 两段自编连续分桶。分钟内成交价相同，午休两侧价格和手数不同。
func TestSessions(t *testing.T) {
	o := minutecsv.Options{
		ID:    model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600008"},
		Dates: model.DateRange{Start: "2000-02-01", End: "2000-02-01"}, Layout: minutecsv.Split,
		Period: stock.Minute1, Basis: stock.Unadjusted, Status: stock.Provisional, Currency: model.CurrencyCNY,
		VolumeUnit: model.UnitLot, SharesPerLot: 100, AmountUnit: model.UnitCurrency,
	}
	for _, label := range []stock.Label{stock.StartLabel, stock.EndLabel} {
		o.Label = label
		var lines []string
		for i, minute := range []int{9*60 + 30, 13 * 60} {
			if label == stock.EndLabel {
				minute++
			}
			for j := 0; j < 120; j++ {
				at := time.Date(2000, 2, 1, 0, minute+j, 0, 0, time.UTC)
				price, lots := 1100+20*i+j%7, i+1
				p := fmt.Sprintf("%d.%02d", price/100, price%100)
				lines = append(lines, fmt.Sprintf("%s,%s,%s,%s,%s,%d,%d\n", at.Format("2006-01-02,15:04"), p, p, p, p, lots, price*lots))
			}
		}
		all := strings.Join(lines, "")
		if err := run(strings.NewReader(all), o); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if label == stock.EndLabel {
			if err := run(strings.NewReader("2000-02-01,09:30,10,10,10,10,1,1000\n"+all), o); !errors.Is(err, stock.ErrBarAlignment) {
				t.Errorf("多出竞价行应报错位: %v", err)
			}
			if err := run(strings.NewReader(strings.Replace(all, lines[119], "", 1)), o); !errors.Is(err, stock.ErrBarGap) {
				t.Errorf("午休前缺行应报缺口: %v", err)
			}
			if err := run(strings.NewReader(all+lines[120]), o); err == nil {
				t.Error("未拒绝重复行")
			}
		}
	}
}
