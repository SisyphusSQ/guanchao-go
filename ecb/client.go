// Package ecb 直连欧洲中央银行最近 90 日欧元参考价 XML，仅用于本人研究。
// 数据来自 ECB statistics。每日参考价不代表可成交的买卖价格，也不是人民币中间价。
package ecb

import (
	"context"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 是 ECB 直接发布的欧元参考汇率来源名。
	Source = "ecb"
	// Market 标识欧元区参考报价。
	Market model.Market = "EA"
	// Base 是 ECB 公布的固定基准币。
	Base    model.Currency = "EUR"
	origin                 = "https://www.ecb.europa.eu"
	dataset                = origin + "/stats/eurofxref/eurofxref-hist-90d.xml"
	zone                   = "Europe/Berlin"
)

// Config 指定可信单跳传输。调用方负责并发安全和空闲连接释放。
type Config struct {
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不展开传输细节。
func (Config) String() string { return "ecb.Config" }

// GoString 不展开传输细节。
func (c Config) GoString() string { return c.String() }

// Query 请求 Counters 中各币种相对于一欧元的参考价。指定 Dates 或 Latest，二选一。
// Latest 只取同一份 XML 的最新业务日，当日缺失的币种不回退到早期报价。
type Query struct {
	Counters []model.Currency
	Dates    []model.Date
	Latest   bool
}

// Observation 保留来源、业务日期、原始方向、数量和参考价小数精度。
// XML 只有日期，不披露逐笔观测、首次发布时刻或修订版号。采集时间见 Result.Meta。
type Observation struct {
	Date               model.Date
	Zone               string
	Publisher, Subject string
	Reference          fx.Reference
}

var scope = guanchao.Scope{Market: Market, Granularity: "day"}

func (q Query) describe() (guanchao.Scope, error) {
	if len(q.Counters) == 0 || q.Latest == (len(q.Dates) > 0) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := map[model.Currency]bool{}
	for _, c := range q.Counters {
		if err := (fx.Pair{Base: Base, Counter: c}).Validate(); err != nil {
			return guanchao.Scope{}, model.NewError(model.ErrInvalidRequest, err)
		}
		if seen[c] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[c] = true
	}
	dates := map[model.Date]bool{}
	for _, d := range q.Dates {
		if d.Validate() != nil || dates[d] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		dates[d] = true
	}
	return scope, nil
}

var endpoint = guanchao.NewEndpoint[Query, Observation]("fx.reference", Query.describe)

// ReferenceEndpoint 取得当前 ECB 近 90 日 XML 中的参考价。
func ReferenceEndpoint() *guanchao.Endpoint[Query, Observation] { e := *endpoint; return &e }

// NewClient 为个人非商业研究注册参考价。调用需显式指定 admission.PersonalResearch。
// 单客户端单并发、发送至少间隔一分钟。建议按每日发布节奏复用一次查询，不自动重试。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 1 << 20,
		Policy: guanchao.HTTPPolicy{MinInterval: time.Minute, MaxConcurrent: 1}}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, opts...)...)
	p := builtin.Bind(Source, model.MethodOnline, fetch)
	if err := guanchao.RegisterFor(c, ReferenceEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, p, guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetch(ctx context.Context, q Query, cursor string) (guanchao.Page[Observation], error) {
	var page guanchao.Page[Observation]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: dataset})
	if err != nil {
		return page, err
	}
	if resp.StatusCode != http.StatusOK {
		return page, model.ErrProtocol
	}
	now, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &now, Coverage: model.Coverage{Market: Market}}
	err = decode(ctx, q, resp.Body, &page.Result)
	return page, err
}
