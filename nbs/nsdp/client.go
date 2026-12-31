// Package nsdp 只读国家统计局在 SDDS 框架下发布的中国国家主要数据表。
// 每次取得所选行的最新期和前一期。两期是不同的观察期，不是两次发布的历史版本。
package nsdp

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 只表示国家统计局英文站的 NSDP 主表，独立于数据发布 RSS。
	Source  = "nbs-nsdp"
	origin  = "https://www.stats.gov.cn"
	pageURL = origin + "/english/Statisticaldata/nsdp/201508/t20150819_1232260.html"
	maxBody = 8 << 20
)

// Config 由使用者提供可信单跳传输，不使用账号、不跟随跳转。
type Config struct {
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不输出传输配置。
func (Config) String() string { return "nsdp.Config" }

// GoString 不输出传输配置。
func (c Config) GoString() string { return c.String() }

// Query 明确选取一个或多个不重复的统计行，不按历史截止时刻回查。
type Query struct{ Series []Series }

var scope = guanchao.Scope{Market: model.MarketCN, Granularity: "snapshot"}
var endpoint = guanchao.NewEndpoint[Query, Observation]("macro.nsdp", func(q Query) (guanchao.Scope, error) {
	if len(q.Series) == 0 {
		return scope, model.ErrInvalidRequest
	}
	seen := make(map[Series]bool)
	for _, s := range q.Series {
		if _, ok := specs[s]; !ok {
			return scope, model.NewError(model.ErrInvalidRequest, macro.ErrUnknownSeries)
		}
		if seen[s] {
			return scope, model.ErrInvalidRequest
		}
		seen[s] = true
	}
	return scope, nil
})

// Endpoint 返回两期快照查询端点。按请求顺序返回各行，最新期在前。
func Endpoint() *guanchao.Endpoint[Query, Observation] { ep := *endpoint; return &ep }

// NewClient 注册固定主表。仅限获权本人非商业研究，每次查询一个 GET。
// 客户端至少间隔一分钟，不重试。多个客户端及其他同站调用由使用者协调。
func NewClient(config Config, options ...guanchao.Option) (*guanchao.Client, error) {
	if config.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: config.Transport, Diagnose: config.Diagnose,
		Policy: guanchao.HTTPPolicy{MinInterval: time.Minute, MaxConcurrent: 1, MaxAttempts: 1}, MaxResponseBytes: maxBody}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, options...)...)
	p := builtin.Bind(Source, model.MethodOnline, fetch)
	if err := guanchao.RegisterFor(c, Endpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, p, guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetch(ctx context.Context, q Query, cursor string) (guanchao.Page[Observation], error) {
	var page guanchao.Page[Observation]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: pageURL})
	if err != nil {
		return page, err
	}
	if resp.StatusCode != http.StatusOK {
		return page, model.ErrProtocol
	}
	if resp.ContentType != "" {
		typ, params, e := mime.ParseMediaType(resp.ContentType)
		if e != nil || typ != "text/html" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
			return page, model.ErrProtocol
		}
	}
	now := time.Now()
	collected, err := model.ParseInstant(now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Coverage: model.Coverage{Market: model.MarketCN}, Precision: model.PrecisionDate, Origin: model.OriginRaw, Collected: &collected}
	today, err := model.DateAt(now, "Asia/Shanghai")
	if err != nil {
		return page, err
	}
	snap, err := parse(ctx, resp.Body)
	if err != nil {
		return page, err
	}
	if snap.updated > today {
		return page, model.NewError(model.ErrData, model.ErrTimeUncertain)
	}
	out.Completeness = model.Complete
	for _, s := range q.Series {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		snap.selectRow(out, s)
	}
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}
