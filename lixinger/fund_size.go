package lixinger

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/fundseries"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// FundSizes 是公募基金份额及规模原报产品。
const FundSizes Product = "fund/shares"

// FundSize 的总量合并场内外，不代表已确认全部份额类别。
// 来源字段未声明倍率，Currency 来自调用方，Echoed 标明是否有代码回显。
type FundSize struct {
	Code, Zone                                               string
	Day                                                      model.Date
	Currency                                                 model.Currency
	Echoed                                                   bool
	TotalShares, TotalAssets, ExchangeShares, ExchangeAssets *model.Decimal
}

// Measure 仅在用户已独立核清两列单位后使用。channel 为空选场内外合计，
// fund.Exchange 选场内列。没有场外独立列时不做相减推算。
func (r FundSize) Measure(channel fund.Channel, quantity, money model.Unit) (fund.Size, error) {
	s, a := r.TotalShares, r.TotalAssets
	switch channel {
	case "":
	case fund.Exchange:
		s, a = r.ExchangeShares, r.ExchangeAssets
	default:
		return fund.Size{}, model.ErrUnsupported
	}
	value := func(n *model.Decimal, unit model.Unit, currency model.Currency, base model.Unit) (model.Value, error) {
		v := model.Value{Unit: unit, Currency: currency}
		if n == nil {
			v.Missing = model.MissingEmpty
		} else {
			if n.Sign() < 0 {
				return model.Value{}, model.ErrInvalidValue
			}
			copyOf := *n
			v.Number = &copyOf
		}
		if _, err := v.Convert(base, nil); err != nil {
			return model.Value{}, err
		}
		return v, nil
	}
	qty, err := value(s, quantity, "", model.UnitFundShare)
	if err != nil {
		return fund.Size{}, err
	}
	amount, err := value(a, money, r.Currency, model.UnitCurrency)
	if err != nil {
		return fund.Size{}, err
	}
	return fund.Size{Shares: qty, Assets: amount}, nil
}

var sizeEndpoint = guanchao.NewEndpoint[FundDailyQuery, FundSize]("fund.reported_size", FundDailyQuery.describe)

// FundSizeEndpoint 查询精确日期上的总量与场内列，不自动补齐缺失一侧。
func FundSizeEndpoint() *guanchao.Endpoint[FundDailyQuery, FundSize] { ep := *sizeEndpoint; return &ep }

func fetchFundSize(ctx context.Context, q FundDailyQuery, cursor string) (guanchao.Page[FundSize], error) {
	s, _ := q.describe()
	page, err := historyRows(ctx, FundSizes, q.Code, *s.Dates, q.Limit, cursor, func(raw json.RawMessage) (FundSize, error) {
		var x struct {
			Date, StockCode string
			S, As           json.RawMessage
			ExchangeShares  json.RawMessage `json:"et_shares"`
			ExchangeAssets  json.RawMessage `json:"et_as"`
		}
		var v FundSize
		if json.Unmarshal(raw, &x) != nil || x.StockCode != "" && x.StockCode != q.Code {
			return v, model.ErrProtocol
		}
		d, err := date(x.Date)
		if err != nil || d == "" {
			return v, model.ErrInvalidTime
		}
		v = FundSize{Code: q.Code, Zone: zone, Day: d, Currency: q.Currency, Echoed: x.StockCode != ""}
		for _, item := range []struct {
			raw json.RawMessage
			dst **model.Decimal
		}{{x.S, &v.TotalShares}, {x.As, &v.TotalAssets}, {x.ExchangeShares, &v.ExchangeShares}, {x.ExchangeAssets, &v.ExchangeAssets}} {
			n, err := decimal(item.raw)
			if err != nil {
				return v, err
			}
			if n != nil && n.Sign() < 0 {
				return v, model.ErrData
			}
			*item.dst = n
		}
		return v, nil
	})
	if err != nil {
		return page, err
	}
	fundseries.Select(&page.Result, q.Days, fund.ErrMissingSize, func(v FundSize, _ model.Date) (model.Date, error) {
		if v.TotalShares == nil || v.TotalAssets == nil || (v.ExchangeAssets == nil) != (v.ExchangeShares == nil) {
			return v.Day, errors.Join(fund.ErrMissingSize, model.ErrUnitMismatch)
		}
		return v.Day, model.ErrUnitMismatch
	})
	return page, nil
}
