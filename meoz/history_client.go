package meoz

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 是猫爪在线服务的公开标识。
	Source        = "meoz"
	historyOrigin = "https://hist.meoz.cn:6688"
)

// Product 是调用方已核准的账户产品，不由套餐名推定。
type Product string

// HistoryConfig 仅供本人已确认产品、运行环境及额度的账户。
// Transport 须可信、单跳且不记录含凭据的请求体。Windows 可加严本客户端的共享限制。
type HistoryConfig struct {
	Token    guanchao.TokenSource `json:"-"`
	Products []Product
	Windows  []guanchao.HTTPWindow
	// AllowQAText 仅在已确认本人有权读取互动问答正文时设置。每次查询还需显式选择正文。
	AllowQAText bool
	Transport   http.RoundTripper             `json:"-"`
	Diagnose    func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏账户配置。
func (HistoryConfig) String() string { return "meoz.HistoryConfig" }

// GoString 隐藏调试输出中的账户配置。
func (c HistoryConfig) GoString() string { return c.String() }

type historyRequest struct {
	Product Product `json:"apiname"`
	Fields  string  `json:"fields"`
	Params  struct {
		Date    string `json:"date"`
		Symbols string `json:"symbols,omitempty"`
		Version string `json:"version"`
		Limit   int    `json:"limit"`
		Offset  int    `json:"offset"`
	} `json:"params"`
}

// NewHistoryClient 注册指定历史产品，所有请求在本客户端内共享单并发、
// 每秒两次和滚动 24 小时十万次上限。账户还须预留跨站、其他进程和单接口的更紧预算。
// 选用历史逐笔时再按滚动 24 小时合计一百次限制本客户端。
// 不读环境变量，不自动刷新产品权限、重发失败请求或切换到日内库。
func NewHistoryClient(cfg HistoryConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Products) == 0 {
		return nil, model.ErrInvalidRequest
	}
	allowed := make(map[Product]string)
	allowShares := false
	allowTrades := slices.Contains(cfg.Products, Level2Trades)
	config := guanchao.HTTPConfig{Source: Source, Origin: historyOrigin, Transport: cfg.Transport, Diagnose: cfg.Diagnose,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Second / 2}}
	auth := guanchao.WithHTTPJSONToken(config, cfg.Token, "apikey", func(r guanchao.HTTPRequest) bool {
		var request historyRequest
		if r.URL != historyOrigin+"/api" {
			return false
		}
		if allowTrades && permittedLevel2(r.Body) || allowShares && permittedShare(r.Body) {
			return true
		}
		if strictjson.Decode(r.Body, &request) != nil {
			return false
		}
		fields, ok := allowed[request.Product]
		if !ok {
			return false
		}
		if request.Product == InteractiveQA {
			return request.Params.Symbols != "" && (request.Fields == fields || cfg.AllowQAText && request.Fields == qaTextFields)
		}
		return request.Params.Symbols == "" && request.Fields == fields
	})
	limits := append([]guanchao.HTTPWindow{{Requests: 2, Period: time.Second}, {Requests: 100000, Period: 24 * time.Hour}}, cfg.Windows...)
	if allowTrades {
		limits = append(limits, guanchao.HTTPWindow{Requests: 100, Period: 24 * time.Hour})
	}
	c := guanchao.NewClient(append([]guanchao.Option{auth, guanchao.WithHTTPQuota(Source, limits...)}, opts...)...)
	for _, product := range cfg.Products {
		var err error
		switch product {
		case CompanyAnnouncements:
			allowed[product] = announcements.fields
			err = announcements.register(c, AnnouncementEndpoint())
		case InteractiveQA:
			allowed[product] = qaFields
			err = registerQA(c, cfg.AllowQAText)
		case Level2Trades:
			err = registerStockGrain(c, historyOrigin, Level2TradeEndpoint(), fetchLevel2, "tick")
		case NewShares:
			allowShares = true
			err = registerStock(c, historyOrigin, NewShareEndpoint(), fetchNewShare)
		default:
			return nil, model.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

type historyProduct[T any] struct {
	product Product
	fields  string
	decode  func(historyRow) (T, error)
}

var historyScope = guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "day"}

func (h historyProduct[T]) register(c *guanchao.Client, ep *guanchao.Endpoint[HistoryQuery, T]) error {
	return guanchao.RegisterFor(c, ep, Source, model.MethodOnline, []guanchao.Scope{historyScope},
		builtin.Bind(Source, model.MethodOnline, h.fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (h historyProduct[T]) fetch(ctx context.Context, q HistoryQuery, cursor string) (guanchao.Page[T], error) {
	return h.fetchFor(ctx, q, cursor, "")
}

func (h historyProduct[T]) fetchFor(ctx context.Context, q HistoryQuery, cursor, symbol string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	req := historyRequest{Product: h.product, Fields: h.fields}
	req.Params.Date = strings.ReplaceAll(string(q.Day), "-", "")
	req.Params.Version = "all"
	req.Params.Symbols = symbol
	req.Params.Limit = q.Limit
	result := h.collect(ctx, q, model.MethodOnline, func(offset int) ([]byte, model.Instant, error) {
		req.Params.Offset = offset
		body, err := json.Marshal(req)
		if err != nil {
			return nil, model.Instant{}, model.ErrInvalidRequest
		}
		r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodPost, URL: historyOrigin + "/api",
			ContentType: "application/json", Body: body, RequireAuth: true})
		if err != nil {
			if r.StatusCode == http.StatusUnprocessableEntity {
				return nil, model.Instant{}, model.NewError(model.ErrInvalidRequest, err)
			}
			return nil, model.Instant{}, err
		}
		at, err := quotereport.Received(r)
		return r.Body, at, err
	})
	return guanchao.Page[T]{Result: result}, nil
}
