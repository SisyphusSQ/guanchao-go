// Package top369 提供 369 数据持权账户的盘后板块资金原报。
// 每项能力单独登记，只供使用者本人研究。
package top369

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Source 是保留来源名。
const Source = "top369"
const origin = "https://api.369.top"

// Product 对应本人已核准的一个产品，名称与固定路径一一对应。
type Product string

const (
	IndustryFlows Product = "/api/a/industry/flow"
	ConceptFlows  Product = "/api/a/stock/concept_flow"
)

// Config 仅接受已获权产品和可用窗口。Transport 必须为可信单跳，不能重试、
// 跟随重定向或记录认证头和原始响应。
type Config struct {
	Products  []Product
	Token     gc.TokenSource `json:"-"`
	Windows   []gc.HTTPWindow
	Transport http.RoundTripper       `json:"-"`
	Diagnose  func(gc.HTTPDiagnostic) `json:"-"`
}

// String 不展开认证或传输配置。
func (Config) String() string { return "top369.Config" }

// GoString 不展开认证或传输配置。
func (c Config) GoString() string { return c.String() }

// NewClient 只为本人订购且显式指定的产品注册查询。
// 单客户端串行，行业单品按基础版设限，启用概念时按专业版设限。
// 多客户端、其他产品及重启前的消耗需先扣除，再配置实际剩余窗口。
func NewClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	if cfg.Transport == nil || len(cfg.Products) == 0 || len(cfg.Windows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	products := slices.Clone(cfg.Products)
	for i, p := range products {
		if (p != IndustryFlows && p != ConceptFlows) || slices.Contains(products[:i], p) {
			return nil, model.ErrInvalidRequest
		}
	}
	token := cfg.Token
	h := gc.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 8 << 20,
		Policy: gc.HTTPPolicy{MaxConcurrent: 1, MaxAttempts: 1},
		Credentials: func(ctx context.Context, q gc.HTTPRequest) (http.Header, error) {
			u, err := url.Parse(q.URL)
			if err != nil || q.Method != http.MethodGet || u.Scheme != "https" || u.Host != "api.369.top" || u.User != nil || !slices.Contains(products, Product(u.EscapedPath())) {
				return nil, model.ErrUnauthorized
			}
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"X-API-Key": {key}}, nil
		}}
	minute, daily := 120, 10000
	if slices.Contains(products, ConceptFlows) {
		minute, daily = 180, 20000
	}
	windows := append([]gc.HTTPWindow{{Requests: minute, Period: time.Minute}, {Requests: daily, Period: 24 * time.Hour}}, cfg.Windows...)
	options := []gc.Option{gc.WithHTTP(h), gc.WithHTTPQuota(Source, windows...)}
	c := gc.NewClient(append(options, opts...)...)
	scope := []gc.Scope{{Market: model.MarketCN, Granularity: "day"}}
	for _, p := range products {
		provider := builtin.Bind(Source, model.MethodOnline, p.fetch)
		if err := gc.RegisterFor(c, p.endpoint(), Source, model.MethodOnline, scope, provider, gc.Local|gc.Server|gc.Scheduled); err != nil {
			return nil, err
		}
	}
	return c, nil
}
