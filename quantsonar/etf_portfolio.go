package quantsonar

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/fundseries"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ETFPortfolios 是 ETF 持仓明细产品，与每日申赎清单和行情分开。
const ETFPortfolios Product = "portfolio"

// ETFPortfolioQuery 按本人已确认的人民币计价沪深 ETF 和公告日查询。
// 公告日不是报告期末，也不代表当天零点已经可以取得。
type ETFPortfolioQuery struct {
	ID        model.InstrumentID
	Currency  model.Currency
	Announced model.Date
}

func (q ETFPortfolioQuery) describe() (guanchao.Scope, error) {
	s, err := (ETFDailyQuery{ID: q.ID, Currency: q.Currency, Days: []model.Date{q.Announced}}).describe()
	if err == nil && q.Currency != model.CurrencyCNY {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return s, err
}

// ETFHolding 保留带后缀的持仓证券原码。两种比值分别以股票市值、流通股本为分母，
// 不是占基金净值的权重。倍率待核，不转成百分数。PeriodEnd 是持仓所属报告期末。
type ETFHolding struct {
	ID                          model.InstrumentID
	Symbol, Constituent, Zone   string
	Announced, PeriodEnd        model.Date
	Quantity, MarketValue       model.Value
	StockValueRatio, FloatRatio *model.Decimal
}

var etfPortfolioEndpoint = guanchao.NewEndpoint[ETFPortfolioQuery, ETFHolding]("etf.reported_holdings", ETFPortfolioQuery.describe)

// ETFPortfolioEndpoint 查询单公告日持仓原报，不按行数推断全量或重仓。
func ETFPortfolioEndpoint() *guanchao.Endpoint[ETFPortfolioQuery, ETFHolding] {
	ep := *etfPortfolioEndpoint
	return &ep
}

func fetchETFPortfolio(ctx context.Context, q ETFPortfolioQuery, cursor string) (guanchao.Page[ETFHolding], error) {
	if cursor != "" {
		return guanchao.Page[ETFHolding]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	params := url.Values{"symbol": {etfSymbol(q.ID)}, "ann_date": {strings.ReplaceAll(string(q.Announced), "-", "")}}
	coverage := model.Coverage{Market: q.ID.Market, Dates: &model.DateRange{Start: q.Announced, End: q.Announced}}
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: coverage}
	page, err := rows(ctx, "/v1/etf/portfolio", params, meta, 6000, func(raw json.RawMessage) (ETFHolding, error) {
		var x struct {
			Symbol      string
			Constituent string `json:"con_symbol"`
			Announced   string `json:"ann_date"`
			End         string `json:"end_date"`
			Amount, MKV json.RawMessage
			StockValue  json.RawMessage `json:"stk_mkv_ratio"`
			Float       json.RawMessage `json:"stk_float_ratio"`
		}
		var v ETFHolding
		if strictjson.DecodeExtensible(raw, &x) != nil || x.Symbol != params.Get("symbol") || strings.TrimSpace(x.Constituent) == "" {
			return v, model.ErrProtocol
		}
		ann, err := date(x.Announced)
		if err != nil || ann != q.Announced {
			return v, model.ErrInvalidTime
		}
		end, err := date(x.End)
		if err != nil || end == "" || end > ann {
			return v, model.ErrInvalidTime
		}
		v = ETFHolding{ID: q.ID, Symbol: x.Symbol, Constituent: x.Constituent, Announced: ann, PeriodEnd: end, Zone: "Asia/Shanghai"}
		if v.Quantity, err = number(x.Amount, model.UnitShare, ""); err != nil {
			return v, err
		}
		if v.MarketValue, err = number(x.MKV, model.UnitCurrency, q.Currency); err != nil {
			return v, err
		}
		stock, err := number(x.StockValue, "", "")
		if err != nil {
			return v, err
		}
		floating, err := number(x.Float, "", "")
		v.StockValueRatio, v.FloatRatio = stock.Number, floating.Number
		return v, err
	})
	if err == nil {
		fundseries.Positions(&page.Result, func(v ETFHolding) fundseries.Position {
			return fundseries.Position{Period: v.PeriodEnd, Code: v.Constituent, Numbers: []*model.Decimal{v.Quantity.Number, v.MarketValue.Number, v.StockValueRatio, v.FloatRatio}}
		})
	}
	return page, err
}
