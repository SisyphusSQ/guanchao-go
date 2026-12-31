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

const (
	// Forecasts 为公司业绩预告，区别于分析师预测。
	Forecasts Product = "forecast"
	// ExpressReports 为未经正式报告确认的业绩快报。
	ExpressReports Product = "express"
)

// Forecast 是发行人预告原报。金额单位为万元，变动幅度按百分数保留。
// 不将净利润默认映射为归母，也不根据历史金额推算缺失界限。
type Forecast struct {
	BusinessQuery
	Symbol, Zone, Type                    string
	Announced                             model.Date
	FirstAnnounced                        model.Date `json:",omitempty"`
	ProfitLower, ProfitUpper, PriorParent model.Value
	ChangeLower, ChangeUpper              model.Value
}

// Express 是快报原报。金额以元、每股项目以元每股、比率以百分数表示。
// UpdateFlag 不代表完整公告版本链。净利润与正式报告归母口径分开。
type Express struct {
	BusinessQuery
	Symbol, Zone, UpdateFlag                                                   string
	Announced                                                                  model.Date
	Revenue, OperatingProfit, TotalProfit, NetProfit, Assets, EquityExMinority model.Value
	DilutedEPS, BookValuePerShare, DilutedROE, NetProfitYoY                    model.Value
}

var forecastEndpoint = guanchao.NewEndpoint[BusinessQuery, Forecast]("finance.reported_forecast", BusinessQuery.describe)
var expressEndpoint = guanchao.NewEndpoint[BusinessQuery, Express]("finance.reported_express", BusinessQuery.describe)

// ForecastEndpoint 按证券和期末查询预告，多次发布分别保留。
func ForecastEndpoint() *guanchao.Endpoint[BusinessQuery, Forecast] {
	ep := *forecastEndpoint
	return &ep
}

// ExpressEndpoint 按证券和期末查询快报，不从快报生成正式报表。
func ExpressEndpoint() *guanchao.Endpoint[BusinessQuery, Express] { ep := *expressEndpoint; return &ep }

type earningsFields map[string]json.RawMessage

func (m earningsFields) text(k string) (string, error) {
	var s string
	if x, ok := m[k]; ok && json.Unmarshal(x, &s) != nil {
		return "", model.ErrProtocol
	}
	return s, nil
}

func (m earningsFields) values(unit model.Unit, currency model.Currency, to map[string]*model.Value) error {
	for key, dst := range to {
		v, err := number(m[key], unit, currency)
		if err != nil {
			return err
		}
		*dst = v
	}
	return nil
}

func earnings[T any](ctx context.Context, q BusinessQuery, cursor string, product Product, decode func(earningsFields, string, model.Date) (T, error)) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	sym, _ := symbol(q.ID)
	args := url.Values{"symbol": {sym}, "period": {strings.ReplaceAll(string(q.PeriodEnd), "-", "")}}
	scope, _ := q.describe()
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: scope.Dates}}
	return rows(ctx, "/v1/financials/"+string(product), args, meta, 20000, func(raw json.RawMessage) (T, error) {
		var zero T
		var m earningsFields
		if strictjson.DecodeExtensible(raw, &m) != nil {
			return zero, model.ErrProtocol
		}
		code, err := m.text("symbol")
		if err != nil || code != sym {
			return zero, model.ErrProtocol
		}
		end, err := m.text("end_date")
		if err != nil || end != args.Get("period") {
			return zero, model.ErrProtocol
		}
		text, err := m.text("ann_date")
		if err != nil || text == "" {
			return zero, model.ErrProtocol
		}
		day, err := date(text)
		if err != nil {
			return zero, err
		}
		return decode(m, code, day)
	})
}

func fetchForecasts(ctx context.Context, q BusinessQuery, cursor string) (guanchao.Page[Forecast], error) {
	return earnings(ctx, q, cursor, Forecasts, func(m earningsFields, sym string, day model.Date) (Forecast, error) {
		v := Forecast{BusinessQuery: q, Symbol: sym, Zone: "Asia/Shanghai", Announced: day}
		var err error
		if v.Type, err = m.text("type"); err != nil || strings.TrimSpace(v.Type) == "" {
			return v, model.ErrProtocol
		}
		first, err := m.text("first_ann_date")
		if err != nil {
			return v, err
		}
		if v.FirstAnnounced, err = date(first); err != nil {
			return v, err
		}
		if v.FirstAnnounced > day {
			return v, model.ErrData
		}
		if err = m.values(model.UnitTenThousand, model.CurrencyCNY, map[string]*model.Value{"net_profit_min": &v.ProfitLower, "net_profit_max": &v.ProfitUpper, "last_parent_net": &v.PriorParent}); err != nil {
			return v, err
		}
		if err = m.values(model.UnitPercent, "", map[string]*model.Value{"p_change_min": &v.ChangeLower, "p_change_max": &v.ChangeUpper}); err != nil {
			return v, err
		}
		for _, pair := range [][2]*model.Decimal{{v.ProfitLower.Number, v.ProfitUpper.Number}, {v.ChangeLower.Number, v.ChangeUpper.Number}} {
			if pair[0] != nil && pair[1] != nil && pair[0].Cmp(*pair[1]) > 0 {
				return v, model.ErrData
			}
		}
		return v, nil
	})
}

func fetchExpress(ctx context.Context, q BusinessQuery, cursor string) (guanchao.Page[Express], error) {
	return earnings(ctx, q, cursor, ExpressReports, func(m earningsFields, sym string, day model.Date) (Express, error) {
		v := Express{BusinessQuery: q, Symbol: sym, Zone: "Asia/Shanghai", Announced: day}
		if day < q.PeriodEnd {
			return v, model.ErrData
		}
		flag, err := m.text("update_flag")
		if err != nil {
			var n json.Number
			if json.Unmarshal(m["update_flag"], &n) != nil {
				return v, err
			}
			flag = n.String()
		}
		v.UpdateFlag = flag
		if err = m.values(model.UnitCurrency, model.CurrencyCNY, map[string]*model.Value{
			"revenue": &v.Revenue, "operate_profit": &v.OperatingProfit, "total_profit": &v.TotalProfit,
			"n_income": &v.NetProfit, "total_assets": &v.Assets, "total_hldr_eqy_exc_min_int": &v.EquityExMinority,
			"diluted_eps": &v.DilutedEPS, "bps": &v.BookValuePerShare,
		}); err != nil {
			return v, err
		}
		if err = m.values(model.UnitPercent, "", map[string]*model.Value{"diluted_roe": &v.DilutedROE, "yoy_net_profit": &v.NetProfitYoY}); err != nil {
			return v, err
		}
		return v, nil
	})
}
