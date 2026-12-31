package sparkdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/tradereport"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const (
	detailOperation = "StockSecuritiesMargin"
	marketOperation = "MarginTradeStats"
	marginSize      = 5
)

// NewMarginDetailClient 只注册单股两融明细，须另有资金与交易模块相应产品权限。
func NewMarginDetailClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	c, err := newClient(cfg, detailOperation, opts...)
	if err != nil {
		return nil, err
	}
	var scopes []gc.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, gc.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "day"})
	}
	if err := gc.RegisterFor(c, flow.ReportedMarginEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchDetail), gc.Local|gc.Server|gc.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

// NewMarginMarketClient 只注册市场汇总，不授予单股明细或股票增发权限。
func NewMarginMarketClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	c, err := newClient(cfg, marketOperation, opts...)
	if err != nil {
		return nil, err
	}
	var scopes []gc.Scope
	for _, v := range []model.Venue{"", model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, gc.Scope{Market: model.MarketCN, Venue: v, Granularity: "day"})
	}
	if err := gc.RegisterFor(c, MarginMarketEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchMarket), gc.Local|gc.Server|gc.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

// MarginMarketQuery 一次只查本人已核准的一个市场范围和一个统计日。
// MarketCode 和 ReportedName 分别是产品字典的入参和返回名称。组合市场 Venue 留空。
type MarginMarketQuery struct {
	Venue                    model.Venue
	Day                      model.Date
	MarketCode, ReportedName string
}

func (q MarginMarketQuery) describe() (gc.Scope, error) {
	if q.Day.Validate() != nil || strings.TrimSpace(q.MarketCode) == "" || strings.TrimSpace(q.ReportedName) == "" {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	// 已知市场名称不能被当作另一市场的字典编码。未知编码由持有人按该产品字典核实。
	switch strings.TrimSpace(q.MarketCode) {
	case "沪市", "深市", "京市", "沪深两市", "沪深京市":
		if q.MarketCode != q.ReportedName {
			return gc.Scope{}, model.ErrInvalidRequest
		}
	}
	if q.Venue == "" {
		if q.ReportedName != "沪深京市" && q.ReportedName != "沪深两市" {
			return gc.Scope{}, model.ErrInvalidRequest
		}
	} else {
		names := map[model.Venue]string{model.VenueXSHG: "沪市", model.VenueXSHE: "深市", model.VenueBJSE: "京市"}
		if names[q.Venue] != q.ReportedName || strings.EqualFold(strings.TrimSpace(q.MarketCode), "ALL") {
			return gc.Scope{}, model.ErrInvalidRequest
		}
	}
	if today, err := model.DateAt(time.Now(), "Asia/Shanghai"); err != nil || q.Day > today {
		return gc.Scope{}, model.ErrNotCovered
	}
	return gc.Scope{Market: model.MarketCN, Venue: q.Venue, Granularity: "day", Dates: &model.DateRange{Start: q.Day, End: q.Day}}, nil
}

// MarginMarket 保存单日原始数字及产品声明，来源没有逐列明确倍率时不做换算。
// Fields 缺键表示没有该列，nil 表示空单元格。组合市场不能作为某个场所的正式总表。
type MarginMarket struct {
	MarginMarketQuery
	Zone, OriginalCode                   string
	Schema, GeneratedAt, Currency, Units string
	FieldUnits                           map[string]string
	Fields                               map[flow.MarginField]*model.Decimal
}

var marketEP = gc.NewEndpoint[MarginMarketQuery, MarginMarket]("margin.reported_market", MarginMarketQuery.describe)

// MarginMarketEndpoint 查询市场汇总，不能由个股明细相加代替。
func MarginMarketEndpoint() *gc.Endpoint[MarginMarketQuery, MarginMarket] {
	ep := *marketEP
	return &ep
}

func fetchMarket(ctx context.Context, q MarginMarketQuery, cursor string) (gc.Page[MarginMarket], error) {
	params := map[string]any{"secuMarketCode": []string{q.MarketCode}, "beginDate": q.Day, "endDate": q.Day, "pageNo": "1", "pageSize": strconv.Itoa(marginSize)}
	return readMargins(ctx, cursor, q.Day, marketOperation, params, nil, func(e envelope, f map[string]json.RawMessage, _ int) (MarginMarket, error) {
		var label, day string
		if json.Unmarshal(f["secumarketcode"], &label) != nil || json.Unmarshal(f["enddate"], &day) != nil || day != string(q.Day) || label != q.ReportedName && label != q.MarketCode {
			return MarginMarket{}, model.ErrProtocol
		}
		c := e.Meta.Contract
		v := MarginMarket{MarginMarketQuery: q, Zone: "Asia/Shanghai", OriginalCode: label, Schema: e.Meta.Schema, GeneratedAt: e.Meta.Generated, Currency: c.Currency, Units: c.label, FieldUnits: c.fields}
		var err error
		v.Fields, err = marginNumbers(f, marketFields)
		return v, err
	})
}

func fetchDetail(ctx context.Context, q flow.TradingDayQuery, cursor string) (gc.Page[flow.ReportedMargin], error) {
	symbol := stockSymbol(q.ID)
	params := map[string]any{"stockObject": []string{symbol}, "beginDate": q.Day, "endDate": q.Day, "pageNo": 1, "pageSize": marginSize}
	return readMargins(ctx, cursor, q.Day, detailOperation, params, &q.ID, func(e envelope, f map[string]json.RawMessage, i int) (flow.ReportedMargin, error) {
		var code, day string
		if json.Unmarshal(f["stockcode"], &code) != nil || json.Unmarshal(f["tradingday"], &day) != nil || day != string(q.Day) || code != symbol && code != q.ID.Code {
			return flow.ReportedMargin{}, model.ErrProtocol
		}
		c := e.Meta.Contract
		if c.Currency != "" && c.Currency != "CNY" {
			return flow.ReportedMargin{}, model.ErrInvalidCurrency
		}
		if c.label != "" && c.label != "per_operation_schema" {
			return flow.ReportedMargin{}, model.ErrUnitMismatch
		}
		raw, err := marginNumbers(f, detailFields)
		if err != nil {
			return flow.ReportedMargin{}, err
		}
		r := flow.ReportedMargin{TradingRow: flow.TradingRow{ID: q.ID, Day: q.Day, Zone: "Asia/Shanghai", Symbol: symbol, Row: i}, OriginalCode: code, Fields: make(map[flow.MarginField]model.Value)}
		for _, spec := range detailFields {
			n, ok := raw[spec.field]
			if !ok {
				continue
			}
			v, err := tradereport.MarginValue(spec.field, n)
			if err != nil {
				return flow.ReportedMargin{}, err
			}
			if label := c.fields[spec.key]; label != "" && !unitMatches(label, v.Unit) {
				return flow.ReportedMargin{}, model.ErrUnitMismatch
			}
			r.Fields[spec.field] = v
		}
		return r, nil
	})
}

func unitMatches(label string, u model.Unit) bool {
	if u == model.UnitShare {
		return label == "股" || label == "share" || label == "shares"
	}
	return label == "元" || label == "CNY" || label == "人民币元"
}

// 取同一统计日，不使用多页拼接确定披露版本。明细和市场行只共用响应边界。
func readMargins[T any](ctx context.Context, cursor string, day model.Date, op string, params map[string]any, id *model.InstrumentID, decode func(envelope, map[string]json.RawMessage, int) (T, error)) (gc.Page[T], error) {
	var page gc.Page[T]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
	}
	e, rows, at, err := request(ctx, op, params)
	if err != nil {
		return page, err
	}
	out := &page.Result
	cov := model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Precision: model.PrecisionDate, Origin: model.OriginRaw, Collected: &at, Coverage: cov}
	if len(rows) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}
	fail := func(label string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: label, Instrument: id, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	if len(rows) >= marginSize {
		fail("limit", model.ErrNotCovered, gc.ErrTruncated)
		rows = rows[:marginSize]
	}
	for i, b := range rows {
		if ctx.Err() != nil {
			return gc.Page[T]{}, ctx.Err()
		}
		var f map[string]json.RawMessage
		label := fmt.Sprintf("row.%d", i+1)
		if strictjson.DecodeExtensible(b, &f) != nil || f == nil {
			fail(label, model.ErrProtocol, nil)
			continue
		}
		v, err := decode(e, f, i+1)
		if err != nil {
			kind := model.ErrData
			if errors.Is(err, model.ErrProtocol) {
				kind = model.ErrProtocol
			}
			fail(label, kind, err)
			continue
		}
		out.Records = append(out.Records, model.Record[T]{Value: v})
	}
	if len(out.Records) > 1 {
		fail("day", model.ErrData, gc.ErrKeyConflict)
	}
	fail("coverage", model.ErrNotCovered, flow.ErrMarginCoverage)
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

type fieldSpec struct {
	key   string
	field flow.MarginField
}

var marketFields = []fieldSpec{
	{"financebalance", flow.FinancingBalance}, {"financebuyvalue", flow.FinancingBought}, {"financerepaymentvalue", flow.FinancingRepaid},
	{"securitylendingmargin", flow.LendingRemaining}, {"securitylendingsellvolume", flow.LendingSold},
	{"securitylendingbalance", flow.LendingBalance}, {"margintradingbalance", flow.MarginBalance},
}

var detailFields = []fieldSpec{
	{"financevalue", flow.FinancingBalance}, {"financebuyvalue", flow.FinancingBought}, {"financerefundvalue", flow.FinancingRepaid},
	{"securityvolume", flow.LendingRemaining}, {"securitysellvolume", flow.LendingSold}, {"securityrefundvolume", flow.LendingRepaid},
	{"securityvalue", flow.LendingBalance}, {"tradingvalue", flow.MarginBalance},
}

func marginNumbers(f map[string]json.RawMessage, specs []fieldSpec) (map[flow.MarginField]*model.Decimal, error) {
	out := make(map[flow.MarginField]*model.Decimal)
	for _, s := range specs {
		b, ok := f[s.key]
		if !ok {
			continue
		}
		var raw string
		if json.Unmarshal(b, &raw) != nil {
			return nil, model.ErrProtocol
		}
		if strings.TrimSpace(raw) == "" {
			out[s.field] = nil
			continue
		}
		n, err := (table.Cell{Raw: strings.TrimSpace(raw)}).Decimal()
		if err != nil {
			return nil, err
		}
		out[s.field] = &n
	}
	if len(out) == 0 {
		return nil, model.ErrProtocol
	}
	return out, nil
}
