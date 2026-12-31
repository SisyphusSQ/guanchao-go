package meoz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// IntradayCenter 为账户获准的日内服务中心，与证券挂牌场所无关。
type IntradayCenter string

const (
	// Shenzhen 是深圳日内节点。
	Shenzhen IntradayCenter = "sz"
	// Shanghai 是上海日内节点。
	Shanghai IntradayCenter = "sh"

	// StockBasics 按单券和指定上市状态查当次资料。
	StockBasics Product = "stockbasic"
	// NameChanges 按单券和公告日查一页历史名称段。
	NameChanges Product = "namechange"
	// STFlags 读取单券单日风险标记原报。
	STFlags Product = "st"
	// Suspensions 只查单券单日停复牌原报。
	Suspensions Product = "suspend"
)

// IntradayConfig 仅供本人已确认产品、节点、证券范围、运行环境和预算的账户。
// Transport 须可信、单跳且不记录含凭据的请求体。Windows 可加严客户端的共享限制。
type IntradayConfig struct {
	Center    IntradayCenter
	Token     guanchao.TokenSource `json:"-"`
	Products  []Product
	Windows   []guanchao.HTTPWindow
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏账户配置。
func (IntradayConfig) String() string { return "meoz.IntradayConfig" }

// GoString 隐藏调试输出中的账户配置。
func (c IntradayConfig) GoString() string { return c.String() }

type stockRequest struct {
	Product Product     `json:"apiname"`
	Fields  string      `json:"fields"`
	Params  stockParams `json:"params"`
}

type stockParams struct {
	Symbol   string `json:"symbols"`
	Exchange string `json:"exchange,omitempty"`
	Status   string `json:"list_status,omitempty"`
	AnnStart string `json:"ann_startdate,omitempty"`
	AnnEnd   string `json:"ann_enddate,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	Offset   int    `json:"offset,omitempty"`
	End      string `json:"enddate,omitempty"`
}

func (req stockRequest) permitted() bool {
	p := req.Params
	if len(p.Symbol) != 6 || strings.Trim(p.Symbol, "0123456789") != "" {
		return false
	}
	switch req.Product {
	case STFlags, Suspensions:
		_, err := compactDate(p.End)
		matched := req.Product == STFlags && req.Fields == stFields || req.Product == Suspensions && req.Fields == suspensionFields
		return matched && err == nil && p == (stockParams{Symbol: p.Symbol, End: p.End})
	case StockBasics:
		return req.Fields == listingFields && (p.Exchange == "SSE" || p.Exchange == "SZSE" || p.Exchange == "BSE") && listingStatus(p.Status) &&
			p == (stockParams{Symbol: p.Symbol, Exchange: p.Exchange, Status: p.Status})
	case NameChanges:
		start, e1 := compactDate(p.AnnStart)
		end, e2 := compactDate(p.AnnEnd)
		return req.Fields == nameFields && e1 == nil && e2 == nil && start <= end && p.Limit >= 1 && p.Limit <= 2000 && p.Offset >= 0 &&
			p == (stockParams{Symbol: p.Symbol, AnnStart: p.AnnStart, AnnEnd: p.AnnEnd, Limit: p.Limit, Offset: p.Offset})
	}
	return false
}

// NewIntradayClient 只在明确选择的一个中心启用本人指定的产品。每次 Query 单次请求，
// 本客户端共享单并发、每秒两次、滚动 24 小时一百次上限。跨客户端和站点的预算另核。
func NewIntradayClient(cfg IntradayConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Products) == 0 || cfg.Center != Shenzhen && cfg.Center != Shanghai {
		return nil, model.ErrInvalidRequest
	}
	origin := "https://" + string(cfg.Center) + ".meoz.cn:6688"
	allowed := make(map[Product]bool)
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Second / 2}}
	auth := guanchao.WithHTTPJSONToken(h, cfg.Token, "apikey", func(r guanchao.HTTPRequest) bool {
		var req stockRequest
		return r.URL == origin+"/api" && strictjson.Decode(r.Body, &req) == nil && allowed[req.Product] && req.permitted()
	})
	limits := append([]guanchao.HTTPWindow{{Requests: 2, Period: time.Second}, {Requests: 100, Period: 24 * time.Hour}}, cfg.Windows...)
	c := guanchao.NewClient(append([]guanchao.Option{auth, guanchao.WithHTTPQuota(Source, limits...)}, opts...)...)
	for _, p := range cfg.Products {
		var err error
		switch p {
		case StockBasics:
			err = registerStock(c, origin, ListingEndpoint(), fetchListing)
		case NameChanges:
			err = registerStock(c, origin, NameChangeEndpoint(), fetchNames)
		case STFlags:
			err = registerStock(c, origin, STEndpoint(), fetchST)
		case Suspensions:
			err = registerStock(c, origin, SuspensionEndpoint(), fetchSuspension)
		default:
			return nil, model.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
		allowed[p] = true
	}
	return c, nil
}

func registerStock[Q, T any](c *guanchao.Client, origin string, ep *guanchao.Endpoint[Q, T], fetch func(context.Context, string, Q) (guanchao.Page[T], error)) error {
	return registerStockGrain(c, origin, ep, fetch, "day")
}

func registerStockGrain[Q, T any](c *guanchao.Client, origin string, ep *guanchao.Endpoint[Q, T], fetch func(context.Context, string, Q) (guanchao.Page[T], error), grain string) error {
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		s := historyScope
		s.Venue = v
		s.Granularity = grain
		scopes = append(scopes, s)
	}
	provider := builtin.Bind(Source, model.MethodOnline, func(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
		if cursor != "" {
			return guanchao.Page[T]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
		}
		return fetch(ctx, origin, q)
	})
	return guanchao.RegisterFor(c, ep, Source, model.MethodOnline, scopes, provider, guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func stockScope(id model.InstrumentID, dates *model.DateRange) (guanchao.Scope, error) {
	if id.Validate() != nil || len(id.Code) != 6 || strings.Trim(id.Code, "0123456789") != "" || dates != nil && dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if id.Market != model.MarketCN || id.Asset != model.AssetStock || id.Venue != model.VenueBJSE && !ashare.InSHSZRange(id) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	s := historyScope
	s.Venue = id.Venue
	s.Dates = dates
	return s, nil
}

func compact(d model.Date) string { return strings.ReplaceAll(string(d), "-", "") }

// ErrStockHistory 表示当次原报不能证明历史版本或事件完整。
var ErrStockHistory = errors.New("meoz: unverified stock history")

// stockPage 只读当前请求的一页。服务未提供可复核的稳定版本，不跨页合并。
func stockPage[T matrixRow](ctx context.Context, origin string, req any, m matrix[T], p Page, dates *model.DateRange) (guanchao.Page[T], error) {
	var page guanchao.Page[T]
	body, err := json.Marshal(req)
	if err != nil {
		return page, model.ErrInvalidRequest
	}
	r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodPost, URL: origin + "/api", ContentType: "application/json", Body: body, RequireAuth: true})
	if err != nil {
		if r.StatusCode == http.StatusUnprocessableEntity {
			return page, model.NewError(model.ErrInvalidRequest, err)
		}
		return page, err
	}
	p.HTTPStatus = r.StatusCode
	p.Collected, err = quotereport.Received(r)
	if err != nil {
		return page, err
	}
	out, err := m.read(bytes.NewReader(r.Body), p)
	if out.Meta.Source == "" {
		return page, err
	}
	out.Meta.Source, out.Meta.Method, out.Meta.Coverage.Dates = Source, model.MethodOnline, dates
	for _, rec := range out.Records {
		if rec.Meta != nil {
			rec.Meta.Source, rec.Meta.Method = Source, model.MethodOnline
		}
	}
	for i := range out.Failures {
		f := &out.Failures[i]
		if f.Coverage.Dates == nil {
			f.Coverage = out.Meta.Coverage
		}
		if errors.Is(f.Err, ErrPageBoundary) {
			f.Err = model.NewError(model.ErrNotCovered, errors.Join(ErrPageBoundary, guanchao.ErrTruncated))
		}
	}
	page.Result = out
	return page, nil
}

func unverified[T any](out *model.Result[T]) {
	if len(out.Records) > 0 {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Object: "history", Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrStockHistory)})
	}
}
