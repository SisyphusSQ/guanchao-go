package quantsonar

import (
	"context"
	"encoding/json"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/fundseries"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ETFSizes 为已获权的 ETF 份额及规模产品。
const ETFSizes Product = "share_size"

// ETFSize 按证券代码和交易日保留原报万份、万元。NAV 与 Close 是独立附列，
// 不能替代带版本的正式披露与收盘证据。
type ETFSize struct {
	fund.Size
	ID                           model.InstrumentID
	Symbol, Exchange, Name, Zone string
	Day                          model.Date
	NAV, Close                   model.Value
}

var etfSizeEndpoint = guanchao.NewEndpoint[ETFDailyQuery, ETFSize]("etf.reported_size", func(q ETFDailyQuery) (guanchao.Scope, error) {
	s, err := q.describe()
	if err == nil && q.Currency != model.CurrencyCNY {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return s, err
})

// ETFSizeEndpoint 按本人已核实的人民币计价沪深 ETF 和交易日读取余额。
func ETFSizeEndpoint() *guanchao.Endpoint[ETFDailyQuery, ETFSize] { ep := *etfSizeEndpoint; return &ep }

func fetchETFSize(ctx context.Context, q ETFDailyQuery, cursor string) (guanchao.Page[ETFSize], error) {
	if cursor != "" {
		return guanchao.Page[ETFSize]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	args, meta := q.period()
	exchange := "SSE"
	if q.ID.Venue == model.VenueXSHE {
		exchange = "SZSE"
	}
	args.Set("exchange", exchange)
	page, err := rows(ctx, "/v1/etf/share-size", args, meta, 6000, func(raw json.RawMessage) (ETFSize, error) {
		var x struct {
			Symbol, Exchange string
			Date             string          `json:"trade_date"`
			Name             string          `json:"etf_name"`
			Shares           json.RawMessage `json:"total_share"`
			Assets           json.RawMessage `json:"total_size"`
			NAV, Close       json.RawMessage
		}
		var v ETFSize
		if strictjson.DecodeExtensible(raw, &x) != nil || x.Symbol != args.Get("symbol") || x.Exchange != exchange {
			return v, model.ErrProtocol
		}
		day, err := date(x.Date)
		if err != nil || day == "" {
			return v, model.ErrInvalidTime
		}
		v = ETFSize{ID: q.ID, Day: day, Symbol: x.Symbol, Name: x.Name, Exchange: x.Exchange, Zone: "Asia/Shanghai"}
		if v.Shares, err = number(x.Shares, model.UnitTenThousandFundShares, ""); err != nil {
			return v, err
		}
		if v.Assets, err = number(x.Assets, model.UnitTenThousand, q.Currency); err != nil {
			return v, err
		}
		if v.NAV, err = number(x.NAV, model.UnitCurrency, q.Currency); err != nil {
			return v, err
		}
		if v.Close, err = number(x.Close, model.UnitCurrency, q.Currency); err != nil {
			return v, err
		}
		return v, nil
	})
	if err != nil {
		return page, err
	}
	fundseries.Select(&page.Result, q.Days, fund.ErrMissingSize, func(v ETFSize, _ model.Date) (model.Date, error) {
		if v.Shares.Number != nil && v.Shares.Number.Sign() < 0 || v.Assets.Number != nil && v.Assets.Number.Sign() < 0 {
			return v.Day, model.ErrInvalidValue
		}
		if v.Shares.Number == nil || v.Assets.Number == nil {
			return v.Day, fund.ErrMissingSize
		}
		return v.Day, nil
	})
	return page, nil
}
