// Package nbs 订阅国家统计局网站的数据发布 RSS。仅供有权开展个人研究的调用方
// 低频读取当前发布索引及直接报告的指标，不能据此断言历史覆盖、首次可知时刻或未来计划。
package nbs

import (
	"context"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 是数据发布 RSS 的内置标识，与用户手动取得的统计文件分开。
	Source  = "nbs-rss"
	origin  = "https://www.stats.gov.cn"
	channel = origin + "/sj/zxfb/"
	zone    = "Asia/Shanghai"
)

// Config 由调用方提供可信的单跳传输。SDK 不读取账号或保存原件。
type Config struct {
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏传输细节。
func (Config) String() string { return "nbs.Config" }

// GoString 隐藏传输细节。
func (c Config) GoString() string { return c.String() }

// ReleaseQuery 获取当前订阅中的指定类别发布，按 Zone 展示可能日期范围。
// 订阅没有历史快照参数；如需历史回放，请使用具备通知和数据版本证据的 macro.Calendar。
type ReleaseQuery struct{ Zone string }

var scope = guanchao.Scope{Market: model.MarketCN, Granularity: "event"}

var releases = guanchao.NewEndpoint[ReleaseQuery, Report]("macro.releases", func(q ReleaseQuery) (guanchao.Scope, error) {
	_, err := model.DateAt(time.Now(), q.Zone)
	return scope, err
})

// ReleaseEndpoint 查询当前四类发布索引，范围限 CPI、PPI、PMI 及 GDP 核算公告。
func ReleaseEndpoint() *guanchao.Endpoint[ReleaseQuery, Report] { ep := *releases; return &ep }

// NewClient 注册固定 RSS 栏目。仅限本人低频订阅，明确选择 admission.PersonalResearch。
// 同一客户端单并发、至少间隔一分钟，不跟随跳转或重试。多进程须自行协调频率。
func NewClient(config Config, options ...guanchao.Option) (*guanchao.Client, error) {
	if config.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: config.Transport, Diagnose: config.Diagnose,
		Policy: guanchao.HTTPPolicy{MinInterval: time.Minute, MaxConcurrent: 1}, MaxResponseBytes: 8 << 20}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, options...)...)
	p := builtin.Bind(Source, model.MethodOnline, fetch)
	if err := guanchao.RegisterFor(c, ReleaseEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, p, guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	values := builtin.Bind(Source, model.MethodOnline, fetchIndicators)
	if err := guanchao.RegisterFor(c, IndicatorEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, values, guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	annual := builtin.Bind(Source, model.MethodOnline, fetchAnnual)
	if err := guanchao.RegisterFor(c, AnnualCreditEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, annual, guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	news := builtin.Bind(Source, model.MethodOnline, fetchNews)
	if err := guanchao.RegisterFor(c, NewsEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, news, guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetch(ctx context.Context, q ReleaseQuery, cursor string) (guanchao.Page[Report], error) {
	var page guanchao.Page[Report]
	rows, err := readFeed(ctx, cursor, &page.Result.Meta)
	if err != nil {
		return page, err
	}
	err = decode(ctx, rows, func(v item) (Report, error) { return v.report(q) }, &page.Result)
	return page, err
}

func readFeed(ctx context.Context, cursor string, meta *model.Provenance) ([]item, error) {
	if cursor != "" {
		return nil, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: channel + "rss.xml"})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, model.ErrProtocol
	}
	collected, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	*meta = model.Provenance{Source: Source, Method: model.MethodOnline, Coverage: model.Coverage{Market: model.MarketCN}, Precision: model.PrecisionDate, Origin: model.OriginRaw, Collected: &collected}
	return parseFeed(resp.Body)
}
