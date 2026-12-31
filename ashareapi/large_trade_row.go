package ashareapi

import (
	"encoding/json"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func (q LargeTradeQuery) largeTrade(item json.RawMessage, d AccountDelivery, offset int, fail func(string, model.ErrorKind, error)) LargeTrade {
	var x struct {
		Time, Direction, Code string
		Label                 string `json:"direction_cn"`
		Volume, Amount        json.RawMessage
		Average               json.RawMessage `json:"avg_price"`
	}
	var v LargeTrade
	if strictjson.DecodeExtensible(item, &x) != nil || x.Code != "" && x.Code != stockCode(q.ID) {
		fail("record", model.ErrProtocol, nil)
		return v
	}
	loc, err := time.LoadLocation(minuteZone)
	if err != nil {
		fail("zone", model.ErrData, model.ErrInvalidTime)
		return v
	}
	t, err := time.ParseInLocation(time.DateTime, x.Time, loc)
	if err != nil || len(x.Time) != len(time.DateTime) || t.After(d.Received.Time()) {
		fail("time", model.ErrData, model.ErrInvalidTime)
		return v
	}
	at, err := model.ParseInstant(t.Format(time.RFC3339))
	if err != nil {
		fail("time", model.ErrData, err)
		return v
	}
	v = LargeTrade{TradeDetail: stock.TradeDetail{ID: q.ID, Day: model.Date(t.Format(time.DateOnly)), At: at, Version: "ashareapi-v1.bigorder-flow", RawDirection: x.Direction, Direction: stock.DirectionUnknown},
		AccountDelivery: d, Zone: minuteZone, Symbol: stockCode(q.ID), MinimumCNY: q.MinimumCNY, Offset: offset, DirectionLabel: x.Label}
	// 被动买卖是来源自己的分类，不能直接改成对手方的主动方向。
	side := map[string]string{"1": "被动卖", "2": "主动买", "3": "被动买", "4": "主动卖"}[x.Direction]
	if side == "" || side != x.Label {
		fail("direction", model.ErrData, model.ErrInvalidValue)
	} else if x.Direction == "2" {
		v.Direction = stock.BuyerInitiated
	} else if x.Direction == "4" {
		v.Direction = stock.SellerInitiated
	}
	read := func(field string, raw json.RawMessage, unit model.Unit) *model.Value {
		n, problem := rawNumber(raw)
		if problem != nil {
			fail(field, problem.Kind, problem)
			if problem.Kind == model.ErrNotCovered && raw != nil {
				value := &model.Value{Missing: model.MissingEmpty, Unit: unit}
				if unit == model.UnitCurrency {
					value.Currency = q.Currency
				}
				return value
			}
			return nil
		}
		value := &model.Value{Number: n, Unit: unit}
		if unit == model.UnitCurrency {
			value.Currency = q.Currency
		}
		if n.Sign() <= 0 {
			fail(field, model.ErrData, model.ErrInvalidValue)
		}
		return value
	}
	v.Price = read("avg_price", x.Average, model.UnitCurrency)
	v.Volume = read("volume", x.Volume, model.UnitLot)
	v.Amount = read("amount", x.Amount, model.UnitCurrency)
	if v.Amount != nil && v.Amount.Number != nil && v.Amount.Number.Cmp(model.DecimalFromInt(q.MinimumCNY)) < 0 {
		fail("threshold", model.ErrData, model.ErrInvalidValue)
	}
	return v
}
