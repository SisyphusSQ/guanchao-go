package quantsonar

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// HolderTrades 为重要股东增减持原报。
const HolderTrades Product = "holder_trade"

// HolderTradeQuery 按单股和上海公告日区间核对。调用方须核实该时段的证券身份。
type HolderTradeQuery struct {
	ID    model.InstrumentID
	Dates model.DateRange
}

func (q HolderTradeQuery) describe() (guanchao.Scope, error) {
	if _, err := symbol(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	if q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "event", Dates: &q.Dates}, nil
}

// HolderTrade 分开公告日、增减持区间和来源给出的变动方向。
// 两个比例以百分值计，分母是流通股。数量及均价未核实计量单位，保留来源原数。
type HolderTrade struct {
	ID                                  model.InstrumentID
	Symbol, Zone                        string
	Announced                           model.Date
	Begin, Close                        model.Date `json:",omitempty"`
	Name, Role, Direction               string
	Changed, After, Total, AveragePrice *model.Decimal
	ChangePercent, AfterPercent         *model.Decimal
}

var holderTradeEP = guanchao.NewEndpoint[HolderTradeQuery, HolderTrade]("equity.reported_holder_trades", HolderTradeQuery.describe)

// HolderTradeEndpoint 返回单股增减持原报。不推断公告版本、成交明细或方案累计。
func HolderTradeEndpoint() *guanchao.Endpoint[HolderTradeQuery, HolderTrade] {
	ep := *holderTradeEP
	return &ep
}

func fetchHolderTrades(ctx context.Context, q HolderTradeQuery, cursor string) (guanchao.Page[HolderTrade], error) {
	if cursor != "" {
		return guanchao.Page[HolderTrade]{}, guanchao.ErrCursor
	}
	sym, _ := symbol(q.ID)
	compact := func(d model.Date) string { return strings.ReplaceAll(string(d), "-", "") }
	params := url.Values{"symbol": {sym}, "start_date": {compact(q.Dates.Start)}, "end_date": {compact(q.Dates.End)}}
	m := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}}
	return rows(ctx, "/v1/market/holder-trade", params, m, 6000, func(raw json.RawMessage) (HolderTrade, error) {
		var r struct {
			Symbol      string
			Ann         string          `json:"ann_date"`
			Begin       string          `json:"begin_date"`
			End         string          `json:"close_date"`
			Name        string          `json:"holder_name"`
			Role        string          `json:"holder_type"`
			Direction   string          `json:"in_de"`
			Changed     json.RawMessage `json:"change_vol"`
			After       json.RawMessage `json:"after_share"`
			Total       json.RawMessage `json:"total_share"`
			ChangeRatio json.RawMessage `json:"change_ratio"`
			AfterRatio  json.RawMessage `json:"after_ratio"`
			Price       json.RawMessage `json:"avg_price"`
		}
		var v HolderTrade
		if strictjson.DecodeExtensible(raw, &r) != nil || r.Symbol != sym || strings.TrimSpace(r.Name) == "" || (r.Direction != "IN" && r.Direction != "DE") {
			return v, model.ErrProtocol
		}
		v = HolderTrade{ID: q.ID, Symbol: sym, Zone: "Asia/Shanghai", Name: r.Name, Role: r.Role, Direction: r.Direction}
		var err error
		if v.Announced, err = date(r.Ann); err != nil || !q.Dates.Contains(v.Announced) {
			return v, model.ErrData
		}
		if v.Begin, err = date(r.Begin); err != nil {
			return v, err
		}
		if v.Close, err = date(r.End); err != nil {
			return v, err
		}
		if v.Close != "" && v.Close < v.Begin {
			return v, model.ErrInvalidTime
		}
		for _, f := range []struct {
			raw json.RawMessage
			dst **model.Decimal
		}{
			{r.Changed, &v.Changed}, {r.After, &v.After}, {r.Total, &v.Total}, {r.Price, &v.AveragePrice},
			{r.ChangeRatio, &v.ChangePercent}, {r.AfterRatio, &v.AfterPercent},
		} {
			x, err := number(f.raw, "", "")
			if err != nil {
				return v, err
			}
			*f.dst = x.Number
		}
		for _, v := range []*model.Decimal{v.After, v.Total, v.AveragePrice, v.AfterPercent} {
			if v != nil && v.Sign() < 0 {
				return HolderTrade{}, model.ErrData
			}
		}
		return v, nil
	})
}
