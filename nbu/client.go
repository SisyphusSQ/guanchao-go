// Package nbu 读取乌克兰国家银行公布的金、银、铂和钯记账价。
// 这些值按生效日和金衡盎司计，不能用于判断交易时段、成交、收盘或结算。
package nbu

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 为乌克兰国家银行来源名。
	Source = "nbu"
	// Market 表示乌克兰。
	Market model.Market = "UA"
	origin              = "https://bank.gov.ua"
)

// Metal 是 NBU 公开列表中的贵金属代码。
type Metal string

const (
	Gold      Metal = "XAU"
	Silver    Metal = "XAG"
	Platinum  Metal = "XPT"
	Palladium Metal = "XPD"
)

var identifiers = map[Metal]string{Gold: "959", Silver: "961", Platinum: "962", Palladium: "964"}

// Query 明确选择生效日期和品种。首尾相距至多六天，均不能为空或重复。
// 同次请求只在内存中提取所选日期和品种，未出现的组合逐项报告。
type Query struct {
	Dates  []model.Date
	Metals []Metal
}

// Reference 保留 NBU 生效日、计算日、代码和记账单价。Calculated 不代表公布时刻。
// Numeric 是来源 r030。Price 是每一金衡盎司（Per 为 troy_ounce）的乌克兰格里夫纳金额。
type Reference struct {
	Effective  model.Date
	Calculated model.Date
	Zone       string
	Metal      Metal
	Numeric    string
	Per        string
	Price      model.Value
}

// Config 接收调用方可信的单跳传输。不使用凭据。
type Config struct {
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏传输配置。
func (Config) String() string { return "nbu.Config" }

// GoString 隐藏传输配置。
func (c Config) GoString() string { return c.String() }

var scope = guanchao.Scope{Market: Market, Granularity: "day"}
var endpoint = guanchao.NewEndpoint[Query, Reference]("commodity.metals_reference", describe)

// ReferenceEndpoint 查询指定日期的贵金属记账价。
func ReferenceEndpoint() *guanchao.Endpoint[Query, Reference] { ep := *endpoint; return &ep }

func (q Query) span() model.DateRange {
	r := model.DateRange{Start: q.Dates[0], End: q.Dates[0]}
	for _, d := range q.Dates[1:] {
		r.Start = min(r.Start, d)
		r.End = max(r.End, d)
	}
	return r
}

func describe(q Query) (guanchao.Scope, error) {
	if len(q.Dates) == 0 || len(q.Metals) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	dates := map[model.Date]bool{}
	for _, d := range q.Dates {
		if dates[d] || d.Validate() != nil {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		dates[d] = true
	}
	span := q.span()
	if last, e := span.Start.AddDays(6); e == nil && span.End > last {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	metals := map[Metal]bool{}
	for _, m := range q.Metals {
		if metals[m] || identifiers[m] == "" {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		metals[m] = true
	}
	return scope, nil
}

// NewClient 注册 NBU 公开记账价。限个人研究，显式使用 admission.PersonalResearch。
// 同一客户端串行且相隔至少一分钟。跨客户端和进程的频率由调用方协调。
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

func fetch(ctx context.Context, q Query, cursor string) (guanchao.Page[Reference], error) {
	var page guanchao.Page[Reference]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	span := q.span()
	compact := func(d model.Date) string { return strings.ReplaceAll(string(d), "-", "") }
	url := origin + "/NBU_Exchange/exchange_site?start=" + compact(span.Start) + "&end=" + compact(span.End) + "&sort=exchangedate&order=desc&json"
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: url})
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
	err = decode(ctx, resp.Body, q, &page.Result)
	return page, err
}
