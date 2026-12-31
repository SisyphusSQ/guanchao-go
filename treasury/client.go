// Package treasury 按月读取美国财政部发布的名义与通胀保值国债平价收益率曲线。
// 仅提供指定业务日、指定期限的官方曲线读数，不自行插值，不代替单债成交价或人民币基准。
package treasury

import (
	"context"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/rate"
)

const (
	// Source 为美国财政部官方利率 XML 来源名。
	Source = "treasury"
	// Market 为美国市场。
	Market model.Market = "US"
	origin              = "https://home.treasury.gov"
	path                = "/resource-center/data-chart-center/interest-rates/pages/xml"
)

// Curve 保留财政部原始数据集标识。NominalPar 是美元名义平价曲线，
// RealPar 是美国通胀保值国债（TIPS）的实际平价曲线。
type Curve string

const (
	NominalPar Curve = "daily_treasury_yield_curve"
	RealPar    Curve = "daily_treasury_real_yield_curve"
)

// Query 显式列出同一自然月内的美国业务日期和来源期限，均不能为空或重复。
// 缺失的日期或期限逐项报告，不按周末推定休市或借用其他曲线。
type Query struct {
	Dates  []model.Date
	Tenors []rate.Tenor
}

// Observation 保存指定曲线的实际发布读数。Date 是纽约业务日，Raw 是原始百分数字符串。
// FeedUpdated 和 EntryUpdated 分别保留 Atom 文档、条目更新时间，不代表首次披露或生效。
type Observation struct {
	Curve        Curve
	Date         model.Date
	Zone         string
	Currency     model.Currency
	Tenor        rate.Tenor
	Field        string
	Raw          string
	Yield        model.Value
	FeedUpdated  *model.Instant `json:",omitempty"`
	EntryUpdated *model.Instant `json:",omitempty"`
}

// Config 接收调用方可信的单跳传输，不使用凭据。
type Config struct {
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏传输配置。
func (Config) String() string { return "treasury.Config" }

// GoString 隐藏传输配置。
func (c Config) GoString() string { return c.String() }

type product struct {
	curve  Curve
	title  string
	fields map[rate.Tenor]string
}

var nominal = product{NominalPar, "DailyTreasuryYieldCurveRateData", map[rate.Tenor]string{
	"1M": "BC_1MONTH", "1.5M": "BC_1_5MONTH", "2M": "BC_2MONTH", "3M": "BC_3MONTH", "4M": "BC_4MONTH", "6M": "BC_6MONTH",
	"1Y": "BC_1YEAR", "2Y": "BC_2YEAR", "3Y": "BC_3YEAR", "5Y": "BC_5YEAR", "7Y": "BC_7YEAR", "10Y": "BC_10YEAR", "20Y": "BC_20YEAR", "30Y": "BC_30YEAR",
}}

var realPar = product{RealPar, "DailyTreasuryRealYieldCurveRateData", map[rate.Tenor]string{
	"5Y": "TC_5YEAR", "7Y": "TC_7YEAR", "10Y": "TC_10YEAR", "20Y": "TC_20YEAR", "30Y": "TC_30YEAR",
}}

var scope = guanchao.Scope{Market: Market, Granularity: "day"}

func (p product) describe(q Query) (guanchao.Scope, error) {
	if len(q.Dates) == 0 || len(q.Tenors) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	dates := map[model.Date]bool{}
	for _, d := range q.Dates {
		if d.Validate() != nil || dates[d] || d[:7] != q.Dates[0][:7] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		dates[d] = true
	}
	seen := map[rate.Tenor]bool{}
	for _, t := range q.Tenors {
		if p.fields[t] == "" {
			return guanchao.Scope{}, model.NewError(model.ErrInvalidRequest, rate.ErrTenor)
		}
		if seen[t] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[t] = true
	}
	return scope, nil
}

var nominalEndpoint = guanchao.NewEndpoint[Query, Observation]("rate.treasury_par", nominal.describe)
var realEndpoint = guanchao.NewEndpoint[Query, Observation]("rate.treasury_real_par", realPar.describe)

// NominalEndpoint 查询名义平价曲线的固定期限收益率。
func NominalEndpoint() *guanchao.Endpoint[Query, Observation] { ep := *nominalEndpoint; return &ep }

// RealEndpoint 查询 TIPS 实际平价曲线的固定期限收益率。
func RealEndpoint() *guanchao.Endpoint[Query, Observation] { ep := *realEndpoint; return &ep }

// NewClient 注册两类月度 XML 查询。限本人研究，显式使用 admission.PersonalResearch。
// 两端点共享单并发和一秒最小发送间隔，按日低频调用，单次查询只发送一次请求。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 1 << 20,
		Policy: guanchao.HTTPPolicy{MinInterval: time.Second, MaxConcurrent: 1}}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, opts...)...)
	for _, op := range []struct {
		ep *guanchao.Endpoint[Query, Observation]
		p  product
	}{{NominalEndpoint(), nominal}, {RealEndpoint(), realPar}} {
		p := builtin.Bind(Source, model.MethodOnline, op.p.fetch)
		if err := guanchao.RegisterFor(c, op.ep, Source, model.MethodOnline, []guanchao.Scope{scope}, p, guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (p product) fetch(ctx context.Context, q Query, cursor string) (guanchao.Page[Observation], error) {
	var page guanchao.Page[Observation]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	day := q.Dates[0]
	url := origin + path + "?data=" + string(p.curve) + "&field_tdr_date_value_month=" + string(day[:4]) + string(day[5:7])
	response, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: url})
	if err != nil {
		return page, err
	}
	if response.StatusCode != http.StatusOK {
		return page, model.ErrProtocol
	}
	now, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &now, Coverage: model.Coverage{Market: Market}}
	err = p.decode(ctx, response.Body, q, &page)
	return page, err
}
