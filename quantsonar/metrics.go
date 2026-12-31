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
	// Indicators 为财务指标原报，按报告期末查询。
	Indicators Product = "indicators"
	// Fundamentals 为交易日估值、股本与换手等来源指标。
	Fundamentals Product = "fundamentals"
)

// IndicatorQuery 需确认该产品本期金额以人民币计。PeriodEnd 是报告日。
type IndicatorQuery struct {
	ID           model.InstrumentID
	PeriodEnd    model.Date
	ConfirmedCNY bool
}

// FundamentalQuery 需确认当日人民币报价与金额口径。TradeDate 是交易日。
type FundamentalQuery struct {
	ID           model.InstrumentID
	TradeDate    model.Date
	ConfirmedCNY bool
}

// MetricRow 返回日期级原报。PeriodEnd 和 TradeDate 只填相应的一项。
// Fields 以接口原名索引。未提供的列不入表，显式 null 保留 Missing。
// 同一期的多次披露不自动选版。没有公告时刻和版本依据，不能直接用于历史回放。
type MetricRow struct {
	ID                              model.InstrumentID
	Symbol, Zone                    string
	PeriodEnd, TradeDate, Announced model.Date `json:",omitempty"`
	Fields                          map[string]model.Value
}

func metricScope(id model.InstrumentID, d model.Date, cny bool, grain string) (guanchao.Scope, error) {
	if !cny || d.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if _, err := symbol(id); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: grain, Dates: &model.DateRange{Start: d, End: d}}, nil
}

func (q IndicatorQuery) describe() (guanchao.Scope, error) {
	return metricScope(q.ID, q.PeriodEnd, q.ConfirmedCNY, "report")
}
func (q FundamentalQuery) describe() (guanchao.Scope, error) {
	return metricScope(q.ID, q.TradeDate, q.ConfirmedCNY, "day")
}

var indicatorsEP = guanchao.NewEndpoint[IndicatorQuery, MetricRow]("finance.reported_indicators", IndicatorQuery.describe)
var fundamentalsEP = guanchao.NewEndpoint[FundamentalQuery, MetricRow]("finance.reported_valuation", FundamentalQuery.describe)

// IndicatorEndpoint 提供财务指标原报。每股项目按元/股，gross_margin 为毛利金额。
func IndicatorEndpoint() *guanchao.Endpoint[IndicatorQuery, MetricRow] {
	ep := *indicatorsEP
	return &ep
}

// FundamentalEndpoint 分开静态、滚动和来源未说明口径的日度数值，不推断复权方式。
func FundamentalEndpoint() *guanchao.Endpoint[FundamentalQuery, MetricRow] {
	ep := *fundamentalsEP
	return &ep
}

type metricSet struct {
	unit  model.Unit
	names string
}

var periodFields = []metricSet{
	{model.UnitCurrency, "eps dt_eps total_revenue_ps revenue_ps bps ocfps"},
	{model.UnitTenThousand, "gross_margin rd_exp"},
	{model.UnitPercent, "roe roe_waa roe_dt roa netprofit_margin grossprofit_margin debt_to_assets roic basic_eps_yoy dt_eps_yoy netprofit_yoy dt_netprofit_yoy"},
	{model.UnitRatio, "current_ratio quick_ratio cash_ratio assets_turn inv_turn ar_turn"},
}
var dayFields = []metricSet{
	{model.UnitCurrency, "close"},
	{model.UnitTenThousand, "total_mv circ_mv"},
	{model.UnitTenThousandShares, "total_share float_share free_share"},
	{model.UnitPercent, "turnover_rate turnover_rate_f dv_ratio dv_ttm"},
	{model.UnitRatio, "volume_ratio pe pe_ttm pb ps ps_ttm"},
}

func fetchIndicators(ctx context.Context, q IndicatorQuery, cursor string) (guanchao.Page[MetricRow], error) {
	s, _ := q.describe()
	return fetchMetrics(ctx, q.ID, s, cursor, "/v1/financials/indicators", "period", 20000, periodFields)
}
func fetchFundamentals(ctx context.Context, q FundamentalQuery, cursor string) (guanchao.Page[MetricRow], error) {
	s, _ := q.describe()
	page, err := fetchMetrics(ctx, q.ID, s, cursor, "/v1/market/fundamentals", "trade_date", 6000, dayFields)
	out := &page.Result
	if len(out.Records) > 1 {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: "trade_date", Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrData, guanchao.ErrKeyConflict)})
	}
	return page, err
}

func fetchMetrics(ctx context.Context, id model.InstrumentID, s guanchao.Scope, cursor, path, dateParam string, limit int, sets []metricSet) (guanchao.Page[MetricRow], error) {
	if cursor != "" {
		return guanchao.Page[MetricRow]{}, guanchao.ErrCursor
	}
	sym, _ := symbol(id)
	day := s.Dates.Start
	label := strings.ReplaceAll(string(day), "-", "")
	params := url.Values{"symbol": {sym}, dateParam: {label}}
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: id.Market, Dates: s.Dates}}
	return rows(ctx, path, params, meta, limit, func(raw json.RawMessage) (MetricRow, error) {
		r := MetricRow{ID: id, Symbol: sym, Zone: "Asia/Shanghai", Fields: make(map[string]model.Value)}
		var h struct {
			Symbol string
			End    string `json:"end_date"`
			Trade  string `json:"trade_date"`
			Ann    string `json:"ann_date"`
		}
		var fields map[string]json.RawMessage
		if strictjson.DecodeExtensible(raw, &h) != nil || h.Symbol != sym || json.Unmarshal(raw, &fields) != nil {
			return r, model.ErrProtocol
		}
		if dateParam == "period" {
			if h.End != label {
				return r, model.ErrProtocol
			}
			r.PeriodEnd = day
			var err error
			r.Announced, err = date(h.Ann)
			if err != nil {
				return r, err
			}
		} else {
			if h.Trade != label {
				return r, model.ErrProtocol
			}
			r.TradeDate = day
		}
		for _, group := range sets {
			var cur model.Currency
			if group.unit == model.UnitCurrency || group.unit == model.UnitTenThousand {
				cur = model.CurrencyCNY
			}
			for name := range strings.FieldsSeq(group.names) {
				b, exists := fields[name]
				if !exists {
					continue
				}
				n, err := number(b, group.unit, cur)
				if err != nil {
					return r, err
				}
				r.Fields[name] = n
			}
		}
		if len(r.Fields) == 0 {
			return r, model.ErrProtocol
		}
		return r, nil
	})
}
