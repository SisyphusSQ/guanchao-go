// Package quantsonar 为本人已获权的产品提供直连接入。不会试用、购买或隐式开通账户。
package quantsonar

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/tradereport"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Source 是 QuantSonar 的保留来源名。
const Source = "quantsonar"
const origin = "https://quantsonar.com"

// Product 表示调用方已核实本人使用范围、服务器条件和档位的单个产品。
type Product string

const (
	// TopList 为股票龙虎榜统计，不能代替席位或完整披露。
	TopList Product = "top-list"
	// TopInst 为上榜的营业部与机构席位明细。
	TopInst Product = "top-inst"
	// Margins 为股票单日融资融券明细。
	Margins Product = "margin"
	// BlockTrades 为大宗交易当日披露原报。
	BlockTrades Product = "block-trade"
)

const (
	// Dividends 为分红送股，不包含配股、增发或完整的历次方案。
	Dividends Product = "dividend"
	// Industries 为当前申万行业路径，不包含归属生效日或历史版本。
	Industries Product = "industries"
)

// Config 只为明确列出的产品注册端点。账户 Key 由 Token 在实际出站前获取。
// Transport 必须是调用方信任的单跳传输，不得重定向或记录认证头。
type Config struct {
	Token    guanchao.TokenSource `json:"-"`
	Products []Product
	// Windows 在默认限制上叠加更紧的账户窗口，不与 WithHTTPQuota 重复设置。
	Windows   []guanchao.HTTPWindow
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏凭据及传输配置。
func (Config) String() string { return "quantsonar.Config" }

// GoString 同样不展开配置。
func (c Config) GoString() string { return c.String() }

// NewClient 只建立本人非商业研究的客户端。由调用方按账户预算复用实例。
// 默认单并发。含 FREE 产品时整客户端按 FREE 额度运行，其余按 PRO 控制间隔。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Products) == 0 {
		return nil, model.ErrInvalidRequest
	}
	token := cfg.Token
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Minute / 200}, MaxResponseBytes: 16 << 20,
		Credentials: func(ctx context.Context, _ guanchao.HTTPRequest) (http.Header, error) {
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			headers := make(http.Header)
			headers.Set("X-API-Key", key)
			return headers, nil
		},
	}
	var windows []guanchao.HTTPWindow
	if slices.ContainsFunc(cfg.Products, func(p Product) bool {
		switch p {
		case Industries, Stocks, IndexDaily, ETFs:
			return true
		}
		return false
	}) {
		h.Policy.MinInterval = time.Minute / 30
		windows = []guanchao.HTTPWindow{{Requests: 30, Period: time.Minute}, {Requests: 100, Period: 24 * time.Hour}}
	}
	options := []guanchao.Option{guanchao.WithHTTP(h)}
	if limits := append(windows, cfg.Windows...); len(limits) > 0 {
		options = append(options, guanchao.WithHTTPQuota(Source, limits...))
	}
	c := guanchao.NewClient(append(options, opts...)...)
	for _, p := range cfg.Products {
		var err error
		switch p {
		case LimitLists:
			err = registerLimitList(c)
		case ConnectFunds, NorthboundHoldings, SouthboundHoldings:
			err = registerConnect(c, p)
		case TopList:
			err = registerStock(c, flow.ReportedListingEndpoint(), "day", tradereport.Listings(Source, origin+"/v1/market/top-list"))
		case BlockTrades:
			err = registerStock(c, flow.ReportedBlockEndpoint(), "day", tradereport.Blocks(Source, origin+"/v1/market/block-trade"))
		case TopInst:
			err = registerStock(c, flow.ReportedSeatEndpoint(), "day", tradereport.Seats(Source, origin+"/v1/market/top-inst"))
		case ETFPortfolios:
			err = registerETFDaily(c, ETFPortfolioEndpoint(), fetchETFPortfolio)
		case ETFSizes:
			err = registerETFDaily(c, ETFSizeEndpoint(), fetchETFSize)
		case ETFNetValues:
			err = registerETFDaily(c, ETFNAVEndpoint(), fetchETFNAV)
		case ETFs:
			err = registerETFs(c)
		case IndexDaily:
			err = registerIndex(c, IndexDailyEndpoint(), fetchIndexDaily)
		case IndexWeights:
			err = registerIndex(c, IndexWeightEndpoint(), fetchIndexWeights)
		case Concepts:
			err = registerConcepts(c)
		case ConceptMembers:
			err = registerConceptMembers(c)
		case Industries:
			err = registerIndustries(c)
		case Stocks:
			err = registerStock(c, StockReferenceEndpoint(), "snapshot", fetchReference)
		case IncomeStatements:
			err = registerStock(c, IncomeStatementEndpoint(), "report", statements[finance.IncomeStatement].fetch)
		case CashFlowStatements:
			err = registerStock(c, CashFlowStatementEndpoint(), "report", statements[finance.CashFlowStatement].fetch)
		case BalanceSheets:
			err = registerStock(c, BalanceSheetEndpoint(), "report", statements[finance.BalanceSheet].fetch)
		case Forecasts:
			err = registerStock(c, ForecastEndpoint(), "report", fetchForecasts)
		case ExpressReports:
			err = registerStock(c, ExpressEndpoint(), "report", fetchExpress)
		case Indicators:
			err = registerStock(c, IndicatorEndpoint(), "report", fetchIndicators)
		case Fundamentals:
			err = registerStock(c, FundamentalEndpoint(), "day", fetchFundamentals)
		case AnalystReports:
			err = registerStock(c, AnalystReportEndpoint(), "event", fetchAnalystReports)
		case HolderCounts:
			err = registerStock(c, HolderCountEndpoint(), "report", fetchCounts)
		case HolderTrades:
			err = registerStock(c, HolderTradeEndpoint(), "event", fetchHolderTrades)
		case MainBusiness:
			err = registerStock(c, BusinessEndpoint(), "report", fetchBusiness)
		case DisclosureDates:
			err = registerStock(c, DisclosureDateEndpoint(), "event", fetchDisclosureDates)
		case Margins:
			err = registerStock(c, flow.ReportedMarginEndpoint(), "day", tradereport.Margins(origin+"/v1/market/margin"))
		case MoneyFlows:
			err = registerStock(c, MoneyFlowEndpoint(), "day", fetchMoneyFlow)
		case Dividends:
			err = registerStock(c, DividendEndpoint(), "event", fetchDividends)
		default:
			return nil, model.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

func registerStock[Q, T any](c *guanchao.Client, ep *guanchao.Endpoint[Q, T], grain string, fetch func(context.Context, Q, string) (guanchao.Page[T], error)) error {
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: grain})
	}
	return guanchao.RegisterFor(c, ep, Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func symbol(id model.InstrumentID) (string, error) {
	if id.Validate() != nil || len(id.Code) != 6 || strings.Trim(id.Code, "0123456789") != "" {
		return "", model.ErrInvalidRequest
	}
	if id.Market != model.MarketCN || id.Asset != model.AssetStock {
		return "", model.ErrUnsupported
	}
	if id.Venue != model.VenueBJSE && !ashare.InSHSZRange(id) {
		return "", model.ErrUnsupported
	}
	switch id.Venue {
	case model.VenueXSHG:
		return id.Code + ".SH", nil
	case model.VenueXSHE:
		return id.Code + ".SZ", nil
	case model.VenueBJSE:
		return id.Code + ".BJ", nil
	}
	return "", model.ErrUnsupported
}

// 官方 v1 无分页。达到可能的截断线时保留有效行和未覆盖原因。
// 仅请求单个接口的明确范围，既不跟随供应商链接，也不续发探测。
func rows[T any](ctx context.Context, path string, params url.Values, meta model.Provenance, limit int, decode func(json.RawMessage) (T, error)) (guanchao.Page[T], error) {
	var page guanchao.Page[T]
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{URL: origin + path + "?" + params.Encode(), Method: http.MethodGet, RequireAuth: true})
	if err != nil {
		if resp.StatusCode == http.StatusUnprocessableEntity {
			return page, model.NewError(model.ErrInvalidRequest, err)
		}
		return page, err
	}
	if resp.StatusCode != http.StatusOK {
		return page, model.ErrProtocol
	}
	now, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	var data []json.RawMessage
	if json.Unmarshal(resp.Body, &data) != nil || data == nil {
		return page, model.ErrProtocol
	}
	meta.Collected = &now
	out := &page.Result
	out.Meta = meta
	if len(data) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}
	for i, raw := range data {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[T]{}, err
		}
		value, err := decode(raw)
		if err != nil {
			kind := model.ErrProtocol
			if errors.Is(err, model.ErrData) || errors.Is(err, model.ErrInvalidTime) {
				kind = model.ErrData
			}
			out.Failures = append(out.Failures, model.Failure{Object: "row." + strconv.Itoa(i+1), Coverage: meta.Coverage, Err: model.NewError(kind, err)})
			continue
		}
		out.Records = append(out.Records, model.Record[T]{Value: value})
	}
	if len(data) >= limit {
		out.Failures = append(out.Failures, model.Failure{Coverage: meta.Coverage, Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)})
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return page, nil
}

func date(text string) (model.Date, error) {
	if text == "" {
		return "", nil
	}
	if len(text) != 8 {
		return "", model.ErrProtocol
	}
	d, err := model.ParseDate(text[:4] + "-" + text[4:6] + "-" + text[6:])
	if err != nil {
		return "", model.ErrData
	}
	return d, nil
}

func number(raw json.RawMessage, unit model.Unit, currency model.Currency) (model.Value, error) {
	v := model.Value{Unit: unit, Currency: currency}
	if len(raw) == 0 || string(raw) == "null" {
		v.Missing = model.MissingEmpty
		return v, nil
	}
	if raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return v, model.ErrProtocol
	}
	n, err := (table.Cell{Raw: string(raw)}).Decimal()
	if err != nil {
		return v, model.ErrData
	}
	v.Number = &n
	return v, nil
}
