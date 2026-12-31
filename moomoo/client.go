// Package moomoo 提供逐项获权的股票回购与最新成交原报。
// 不创建账户、不保存令牌，不访问交易或持仓接口。
package moomoo

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Source 是行情读取接口的保留标识。
const Source = "moomoo"

const origin = "https://webapi.moomoo.com"
const prefix = origin + "/api/v1.0/quote/"
const path = "/corporate-actions/buybacks"

var address = regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `(SH|SZ)\.[0-9]{6}` + regexp.QuoteMeta(path) + `$`)

// Config 的 Token 由持有人提供。仅需行情读取权限。Windows 须覆盖账户的剩余额度。
// Transport 为受信任的单跳传输，不得记录请求头、自动重定向或自行重试。
type Config struct {
	Token     guanchao.TokenSource `json:"-"`
	Windows   []guanchao.HTTPWindow
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不展开认证配置。
func (Config) String() string { return "moomoo.Config" }

// GoString 隐藏传输和令牌。
func (c Config) GoString() string { return c.String() }

// NewClient 默认只取一页。确认整个查询预算后用 guanchao.WithPageLimit 显式调整。
// 所有请求共享当前客户端的单并发、IP 上限和账户窗口。跨应用的实际配额须自行协调。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	c, err := newClient(cfg, address, opts)
	if err != nil {
		return nil, err
	}
	err = guanchao.RegisterFor(c, BuybackEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope(model.VenueXSHG), scope(model.VenueXSHE)}, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func newClient(cfg Config, allowed *regexp.Regexp, opts []guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Windows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	token := cfg.Token
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MaxAttempts: 1},
		Credentials: func(ctx context.Context, req guanchao.HTTPRequest) (http.Header, error) {
			target, _, _ := strings.Cut(req.URL, "?")
			if req.Method != http.MethodGet || !allowed.MatchString(target) {
				return nil, model.ErrUnauthorized
			}
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"Authorization": {"Bearer " + key}}, nil
		}}
	windows := append([]guanchao.HTTPWindow{{Requests: 100, Period: time.Minute}}, cfg.Windows...)
	setup := []guanchao.Option{guanchao.WithHTTP(h), guanchao.WithHTTPQuota(Source, windows...), guanchao.WithPageLimit(1)}
	return guanchao.NewClient(append(setup, opts...)...), nil
}

func scope(venue model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "event"}
}

// BuybackQuery 查询单股。先核实证券身份和上市范围。Limit 为每页条数，1 到 50。
// 来源没有日期筛选和历史快照参数。
type BuybackQuery struct {
	ID    model.InstrumentID
	Limit int
}

func (q BuybackQuery) describe() (guanchao.Scope, error) {
	if q.Limit < 1 || q.Limit > 50 || q.ID.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !ashare.InSHSZRange(q.ID) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return scope(q.ID.Venue), nil
}

func (q BuybackQuery) symbol() string {
	if q.ID.Venue == model.VenueXSHG {
		return "SH." + q.ID.Code
	}
	return "SZ." + q.ID.Code
}

var buybackEP = guanchao.NewEndpoint[BuybackQuery, Buyback]("equity.reported_buybacks", BuybackQuery.describe)

// BuybackEndpoint 返回股票回购原报入口。只供明确选择个人研究用途的持权账户。
func BuybackEndpoint() *guanchao.Endpoint[BuybackQuery, Buyback] { ep := *buybackEP; return &ep }
