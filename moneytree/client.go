// Package moneytree 通过发财树公开的短期链接接口读取沪深北股票目录、人民币 A 股未复权日线及累计因子快照。
// 仅供有权使用所选数据的个人非商业学习研究，调用时须声明 admission.PersonalResearch。
package moneytree

import (
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const (
	// Source 是本适配器的内置在线来源。
	Source = builtin.MoneyTree
	// OriginVersion 标记 v1 个股不复权文件的字段口径，不表示文件不可修订。
	OriginVersion = "moneytree-v1.origin"
	// DateVersion 标记 v1 按日全市场文件的字段口径，不表示文件不可修订。
	DateVersion = "moneytree-v1.date"

	origin         = "https://money-tree.eyunzhu.com"
	downloadOrigin = "https://money-tree-data.eyunzhu.com"
)

// Config 绑定调用方提供的可信单跳传输，不接收凭据。
// 默认一次读取个股文件。ByDate 改为按日读取，跨日须通过 DailyRequest.Expected
// 指定要核对的日期。一个客户端仅在内存中复用最近一次成功取得的日期截面。
// 回调由应用保证并发安全，不得在传输或 Diagnose 中重入本客户端。
type Config struct {
	Transport http.RoundTripper `json:"-"`
	// ConfirmedCNY 是调用方已按证券身份及适用日期核准的人民币 A 股，至少一只。
	// 北市限已核实的 920 代码及其有效期，不代查股票目录或拼接旧代码。
	ConfirmedCNY []model.InstrumentID `json:"-"`
	ByDate       bool
	Policy       guanchao.HTTPPolicy
	Diagnose     func(guanchao.HTTPDiagnostic) `json:"-"`
	Observe      func(Observation)             `json:"-"`
}

// String 隐藏传输和回调。
func (Config) String() string { return "moneytree.Config" }

// GoString 避免调试格式展开配置。
func (c Config) GoString() string { return c.String() }

// Observation 仅供获准的本机逐行核对。页码和 CSV 物理行号从 1 开始，含表头。
// 数字是通过字段验证的原文。回调发生在预期日期、重复和冲突检查之前。
type Observation struct {
	ID                                     model.InstrumentID `json:"-"`
	Date                                   model.Date         `json:"-"`
	Page, Row                              int                `json:"-"`
	Version                                string             `json:"-"`
	Open, High, Low, Close, Volume, Amount string             `json:"-"`
}

// String 不回显核对内容。
func (Observation) String() string { return "moneytree.Observation" }

// GoString 避免调试格式展开核对内容。
func (o Observation) GoString() string { return o.String() }

// NewClient 注册沪深北股票日线。ByDate 还可通过 DailyReferenceEndpoint 核对同一文件的涨跌参考价。
// 构造时不联网，不读取账号或环境变量。
// 一个客户端串行签发与下载，不自动重试。共享出口的其它流量由应用另行协调。
func NewClient(config Config, options ...guanchao.Option) (*guanchao.Client, error) {
	p, err := stockProvider(config)
	if err != nil {
		return nil, err
	}
	return registerDaily(config, p, options)
}

func stockProvider(config Config) (*provider, error) {
	if len(config.ConfirmedCNY) == 0 {
		return nil, model.ErrInvalidRequest
	}
	p := &provider{byDate: config.ByDate, gate: make(chan struct{}, 1), observe: config.Observe, symbols: make(map[string]bool)}
	for _, id := range config.ConfirmedCNY {
		sym := symbol(id)
		if sym == "" {
			return nil, model.ErrInvalidRequest
		}
		if p.byDate && !p.symbols[sym] {
			p.confirmed = append(p.confirmed, id)
		}
		p.symbols[sym] = true
	}
	return p, nil
}

func stockDayScopes() []guanchao.Scope {
	return []guanchao.Scope{
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Granularity: "day"},
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Granularity: "day"},
		{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Granularity: "day"},
	}
}

func registerDaily(config Config, p *provider, options []guanchao.Option) (*guanchao.Client, error) {
	client, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	if err := guanchao.RegisterFor(client, stock.DailyEndpoint(), Source, model.MethodOnline, stockDayScopes(),
		builtin.Bind(Source, model.MethodOnline, p.fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	if len(p.confirmed) > 0 {
		if err := guanchao.RegisterFor(client, dailyReference, Source, model.MethodOnline, []guanchao.Scope{referenceScope},
			builtin.Bind(Source, model.MethodOnline, p.references), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
			return nil, err
		}
	}
	return client, nil
}

type provider struct {
	byDate    bool
	symbols   map[string]bool
	confirmed []model.InstrumentID
	periods   map[string][]model.DateRange
	observe   func(Observation)
	// 整个两步请求串行，避免并发重复下载和签发后排队过期。等待调用可以取消。
	gate   chan struct{}
	issued []time.Time
	last   *snapshot
}

func httpClient(transport http.RoundTripper, policy guanchao.HTTPPolicy, diagnose func(guanchao.HTTPDiagnostic), options []guanchao.Option) (*guanchao.Client, error) {
	if transport == nil || policy.MaxConcurrent < 0 || policy.MaxAttempts < 0 || policy.MaxAttempts > 1 ||
		policy.MinInterval < 0 || policy.AttemptTimeout < 0 || policy.RequestTimeout < 0 || policy.Backoff < 0 {
		return nil, model.ErrInvalidRequest
	}
	policy.MaxConcurrent = 1
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: transport, Policy: policy, Diagnose: diagnose}
	return guanchao.NewClient(append([]guanchao.Option{guanchao.WithPublicDownload(h, downloadOrigin)}, options...)...), nil
}
