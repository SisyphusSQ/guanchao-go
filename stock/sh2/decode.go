package sh2

import (
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

type shape struct {
	start, end                                       model.Date
	fields                                           []string
	price, volume, amount, direction, index, channel int
}

var shapes = map[Layout]shape{
	Tick: {
		start: "2021-12-01", end: "2024-07-07",
		fields: strings.Fields("SecurityID TradeTime TradePrice TradeQty TradeAmount BuyNo SellNo TradeIndex ChannelNo TradeBSFlag BizIndex SendingTime"),
		price:  2, volume: 3, amount: 4, direction: 9, index: 7, channel: 8,
	},
	FpTradeTick: {
		start:  "2023-06-01",
		fields: strings.Fields("SecurityID DateTime TradePrice TradeQty TradeMoney TradeBuyNo TradeSellNo TradeBSFlag TradeIndex TradeChannel"),
		price:  2, volume: 3, amount: 4, direction: 7, index: 8, channel: 9,
	},
	StockTick: {
		start:  "2023-11-27",
		fields: strings.Fields("SecurityID TickTime Type BuyOrderNo SellOrderNo Price Qty TradeMoney TickBSFlag TickIndex ChannelNo SendingTime"),
		price:  5, volume: 6, amount: 7, direction: 8, index: 9, channel: 10,
	},
}

func (f *File) add(s shape, row table.Row) {
	var key Stream
	var business time.Time
	fail := func(field string, cause error) {
		f.counts.Invalid++
		f.issues = append(f.issues, issue{Issue: Issue{Row: row.Number, Field: field, cause: cause}, stream: key, at: business})
	}
	r := row.Cells
	if len(r) != len(s.fields) {
		fail("width", ErrLayout)
		return
	}
	if f.layout == StockTick {
		switch r[2].Raw {
		case "A", "D", "S":
			f.counts.Other++
			return
		case "T":
		default:
			fail("Type", ErrLayout)
			return
		}
	}
	code := r[0].Raw
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		fail("SecurityID", model.ErrInvalidInstrumentID)
		return
	}
	key.ID = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: code}
	if !ashare.InSHSZRange(key.ID) || f.layout == FpTradeTick && !strings.HasPrefix(code, "688") {
		f.counts.Excluded++
		return
	}
	channel, err := strconv.ParseUint(r[s.channel].Raw, 10, 64)
	if err != nil || channel == 0 {
		fail(s.fields[s.channel], model.ErrInvalidValue)
		return
	}
	key.Channel = channel
	at, err := stamp(r[1], f.day)
	if err != nil || !f.accepts(at.Time()) {
		fail(s.fields[1], model.ErrInvalidTime)
		return
	}
	business = at.Time()
	seq, err := strconv.ParseUint(r[s.index].Raw, 10, 64)
	if err != nil || seq == 0 {
		fail(s.fields[s.index], model.ErrInvalidValue)
		return
	}
	detail := stock.TradeDetail{ID: key.ID, Day: f.day, At: at, Sequence: &seq, Grain: stock.TradeGrain{Kind: stock.Tick},
		RawDirection: r[s.direction].Raw, Direction: stock.DirectionUnknown, Fields: make(map[string]string, len(r))}
	for i, c := range r {
		detail.Fields[s.fields[i]] = c.Raw
	}
	switch detail.RawDirection {
	case "B":
		detail.Direction = stock.BuyerInitiated
	case "S":
		detail.Direction = stock.SellerInitiated
	}
	price, err := r[s.price].Decimal()
	if err != nil || price.Sign() <= 0 {
		fail(s.fields[s.price], model.ErrInvalidValue)
		return
	}
	detail.Price = &model.Value{Number: &price, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
	quantity, err := r[s.volume].Decimal()
	if err != nil || quantity.Sign() <= 0 {
		fail(s.fields[s.volume], model.ErrInvalidValue)
		return
	}
	if r[s.amount].Blank {
		detail.Amount = &model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Missing: model.MissingEmpty}
	} else {
		amount, err := r[s.amount].Decimal()
		if err != nil || amount.Sign() < 0 {
			fail(s.fields[s.amount], model.ErrInvalidValue)
			return
		}
		detail.Amount = &model.Value{Number: &amount, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
	}
	f.records[key] = append(f.records[key], entry{detail: detail, quantity: quantity})
	f.counts.Trades++
}

// 时间原数在 XLSX 中可能是科学计数法。只恢复实际存储的十进制位，不推测保存前精度。
func stamp(cell table.Cell, day model.Date) (model.Instant, error) {
	n, err := cell.Decimal()
	if err != nil {
		return model.Instant{}, model.ErrInvalidTime
	}
	s := n.String()
	if len(s) != 16 && len(s) != 17 || !strings.HasPrefix(s, strings.ReplaceAll(string(day), "-", "")) || strings.Trim(s, "0123456789") != "" {
		return model.Instant{}, model.ErrInvalidTime
	}
	return model.ParseInstant(string(day) + "T" + s[8:10] + ":" + s[10:12] + ":" + s[12:14] + "." + s[14:] + "+08:00")
}

// 竞价文件不证明盘后空集，盘后文件也不证明竞价范围。具体场次仍由持有人独立核对。
func (f *File) accepts(at time.Time) bool {
	start, _ := time.Parse(time.RFC3339, string(f.day)+"T15:05:00+08:00")
	if f.layout == FpTradeTick {
		return !at.Before(start) && !at.After(start.Add(25*time.Minute))
	}
	return at.Before(start)
}
