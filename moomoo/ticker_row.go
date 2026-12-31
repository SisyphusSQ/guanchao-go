package moomoo

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func (q TickerQuery) ticker(raw json.RawMessage, scale *int, received model.Instant, fail func(string, model.ErrorKind, error)) (Ticker, error) {
	var x struct {
		Sequence                *uint64 `json:"sequence"`
		Time                    int64   `json:"time"`
		Price, Volume, Turnover json.RawMessage
		Direction               string `json:"ticker_direction"`
		MarketSide              string `json:"pred_side"`
		Period                  string `json:"period_type"`
		TradeType               string `json:"trade_type"`
	}
	var v Ticker
	if strictjson.DecodeExtensible(raw, &x) != nil || x.Period != "NORMAL" || x.MarketSide != "" && x.MarketSide != "NONE" {
		return v, model.ErrProtocol
	}
	t := time.UnixMilli(x.Time).UTC()
	if x.Time <= 0 || t.After(received.Time()) {
		return v, model.ErrInvalidTime
	}
	at, err := model.ParseInstant(t.Format("2006-01-02T15:04:05.000Z"))
	if err != nil {
		return v, err
	}
	d, err := model.DateAt(t, "Asia/Shanghai")
	if err != nil {
		return v, err
	}
	v = Ticker{TradeDetail: stock.TradeDetail{ID: q.ID, Day: d, Version: "moomoo-v1.rt-ticker", At: at, Sequence: x.Sequence, Grain: stock.TradeGrain{Kind: stock.Tick}, RawDirection: x.Direction},
		Symbol: q.symbol(), Zone: "Asia/Shanghai", Received: received, Period: x.Period, TradeType: x.TradeType}
	if x.Sequence == nil {
		fail("sequence", model.ErrNotCovered, nil)
	}
	// tick_type 是方向的旧映射，不能用它推断撮合方式或迟报。
	switch x.Direction {
	case "BUY":
		v.Direction = stock.BuyerInitiated
	case "SELL":
		v.Direction = stock.SellerInitiated
	case "NEUTRAL":
		v.Direction = stock.Neutral
	case "UNKNOWN":
		v.Direction = stock.DirectionUnknown
	default:
		v.Direction = stock.DirectionUnknown
		fail("direction", model.ErrNotCovered, nil)
	}
	number := func(name string, data json.RawMessage) *model.Decimal {
		if data == nil || string(data) == "null" {
			fail(name, model.ErrNotCovered, nil)
			return nil
		}
		n, err := (table.Cell{Raw: string(data)}).Decimal()
		if err != nil || n.Sign() < 0 {
			fail(name, model.ErrData, model.ErrInvalidValue)
			return nil
		}
		if n.Sign() == 0 {
			fail(name, model.ErrData, model.ErrInvalidValue)
		}
		return &n
	}
	if n := number("price", x.Price); n != nil {
		v.Price = &model.Value{Number: n, Unit: model.UnitCurrency, Currency: q.Currency}
	}
	if n := number("turnover", x.Turnover); n != nil {
		v.Amount = &model.Value{Number: n, Unit: model.UnitCurrency, Currency: q.Currency}
	}
	v.RawVolume = number("volume", x.Volume)
	if scale == nil {
		fail("volume_precision", model.ErrNotCovered, model.ErrUnitMismatch)
		return v, nil
	}
	s := *scale
	v.VolumePrecision = &s
	if s < 0 || s > model.MaxDecimalScale {
		fail("volume_precision", model.ErrData, model.ErrInvalidValue)
	} else if v.RawVolume != nil {
		factor, _ := model.ParseDecimal("1" + strings.Repeat("0", s))
		n, err := v.RawVolume.Quo(factor, 0, model.RoundExact)
		if err != nil {
			fail("shares", model.ErrData, err)
		} else {
			v.Volume = &model.Value{Number: &n, Unit: model.UnitShare}
		}
	}
	return v, nil
}
