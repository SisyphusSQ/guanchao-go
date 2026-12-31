package main

import (
	"context"
	"math"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/longbridge"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
	"github.com/SisyphusSQ/guanchao-go/v2/tdx"
)

// 只使用两个自有合成表。构造十进制与 binary32 的中点，核对就近取偶。
func demo(ctx context.Context) (reconcile.Report, error) {
	q, online, file, err := synthetic(ctx)
	if err != nil {
		return reconcile.Report{}, err
	}
	return reconcile.Daily(q, online, file)
}

func synthetic(ctx context.Context) (reconcile.Request, reconcile.Online, reconcile.File, error) {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}
	const day model.Date = "2000-02-01"
	dates := model.DateRange{Start: day, End: day}
	q := reconcile.Request{ID: id, Dates: dates, AsOf: time.Date(2000, 2, 8, 0, 0, 0, 0, time.UTC)}
	var online reconcile.Online
	var file reconcile.File
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai",
		Source: "synthetic-calendar", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: dates},
		[]calendar.Day{{Date: day, Status: calendar.Open, Version: "calendar-v1",
			Published: model.Publication{Day: "2000-01-01", Zone: "Asia/Shanghai"}}})
	if err != nil {
		return q, online, file, err
	}
	q.Calendar = cal
	online.Spec = longbridge.Specification{ID: id, FinalDates: dates, Currency: model.CurrencyCNY,
		PriceUnit: model.UnitCurrency, VolumeUnit: model.UnitLot, SharesPerLot: 200, AmountUnit: model.UnitCurrency, Evidence: "synthetic"}
	timestamp := time.Date(2000, 2, 1, 7, 0, 0, 0, time.UTC).Unix()
	online.Raw = []longbridge.Observation{{ID: id, Date: day, Page: 1, Row: 1, Timestamp: strconv.FormatInt(timestamp, 10),
		Open: "10", High: "11", Low: "9", Close: "10", Volume: "8389", Turnover: "16777217"}}
	value := func(v int64, u model.Unit) model.Value {
		n := model.DecimalFromInt(v)
		c := model.CurrencyCNY
		if u == model.UnitLot || u == model.UnitShare {
			c = ""
		}
		return model.Value{Number: &n, Unit: u, Currency: c}
	}
	row := stock.DailyInput{ID: id, Date: day, Basis: stock.Unadjusted, Status: stock.Final, Version: online.Spec.Version(),
		Open: value(10, model.UnitCurrency), High: value(11, model.UnitCurrency), Low: value(9, model.UnitCurrency), Close: value(10, model.UnitCurrency),
		Volume: value(8389, model.UnitLot), Amount: value(16777217, model.UnitCurrency),
		Lot: &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(200)}}
	online.Bars, err = own(ctx, q, "synthetic-decimal", row)
	if err != nil {
		return q, online, file, err
	}
	file.Version, file.Layout = "synthetic-v1", tdx.AShareDay32LE
	local := stock.DailyInput{ID: id, Date: day, Basis: stock.Unadjusted, Status: stock.Final, Version: file.Version,
		Open: value(1000, model.UnitCent), High: value(1100, model.UnitCent), Low: value(900, model.UnitCent), Close: value(1000, model.UnitCent),
		Volume: value(1677800, model.UnitShare), Amount: value(16777216, model.UnitCurrency)}
	file.Bars, err = own(ctx, q, "synthetic-binary", local)
	if err != nil {
		return q, online, file, err
	}
	raw := tdx.Raw{Date: 20000201, Open: 1000, High: 1100, Low: 900, Close: 1000, Volume: 1677800, AmountBits: math.Float32bits(16777216)}
	file.Raw = model.Result[tdx.Record]{Meta: file.Bars.Result.Meta, Completeness: model.Complete,
		Records: []model.Record[tdx.Record]{{Value: tdx.Record{Member: 1, Number: 1, Input: local, Raw: raw}}}}
	return q, online, file, nil
}

func own(ctx context.Context, q reconcile.Request, name string, rows ...stock.DailyInput) (stock.DailyResult, error) {
	c := guanchao.NewClient()
	s, err := stock.NewDailySource(name, stock.DailySeries{ID: q.ID, Dates: q.Dates, Rows: rows})
	if err != nil {
		return stock.DailyResult{}, err
	}
	if err = s.Register(c); err != nil {
		return stock.DailyResult{}, err
	}
	return stock.QueryDaily(ctx, c, guanchao.Selection{Source: name, Method: model.MethodCustom},
		stock.DailyRequest{ID: q.ID, Dates: q.Dates})
}
