// Package taifex 读取臺灣期貨交易所开放数据集 11319 中指定黄金和布兰特原油合约的日表。
// 不补算主力或连续合约，不把最后成交、每日结算或到期最后结算混用。
package taifex

import (
	"context"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 只对应交易所开放接口，不能用于行情网站或其他产品。
	Source = "taifex"
	origin = "https://openapi.taifex.com.tw"
)

// Product 使用交易所商品代码。
type Product string

const (
	Gold  Product = "GDF" // 黄金，美元/金衡盎司。
	Brent Product = "BRF" // 布兰特原油，新台币/桶。
)

// Session 是交易所分开列示的交易时段。
type Session string

const (
	Regular    Session = "一般"
	AfterHours Session = "盤後"
)

// Key 指定单月合约和时段。Month 为交割月份 YYYYMM，不是最后交易日或报价日。
type Key struct {
	Product Product
	Month   string
	Session Session
}

// Query 只选最新日表内明确列出的单月合约和时段。请求一次日表，不查询历史文件。
type Query struct {
	Keys []Key
}

// Report 是特定交易日和时段的原报。Day 为交易所交易日期，不是夜盘开盘的自然日。
// Per 表示一单位报价的分母，Size 为每口合约的标的单位数。Volume 和 OpenInterest 为口数。
// Last 是最后成交，不推定为正式收盘。SettlementPrice 是每日结算，不是最后结算。
// 原字段空白或占位时 Number 为空。字段缺列或损坏时整个指针为空并报告失败。
type Report struct {
	Key
	Day                   model.Date
	Currency              model.Currency
	Zone                  string
	Per                   string
	Size                  int
	Open, High, Low, Last *model.Value
	SettlementPrice       *model.Value
	Volume, OpenInterest  *model.Value
}

// Config 由持有人确认使用条款、开放数据署名和本人使用范围。传输由调用方提供，不使用账户。
type Config struct {
	TermsConfirmed bool
	Transport      http.RoundTripper             `json:"-"`
	Diagnose       func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏传输设置。
func (Config) String() string { return "taifex.Config" }

// GoString 不展开配置。
func (c Config) GoString() string { return c.String() }

var scope = guanchao.Scope{Market: "TW", Venue: "TAIFEX", Asset: model.AssetFuture, Granularity: "day"}
var endpoint = guanchao.NewEndpoint[Query, Report]("commodity.daily_report", describe)

// DailyEndpoint 返回按交易时段分别读取日表的端点。
func DailyEndpoint() *guanchao.Endpoint[Query, Report] { ep := *endpoint; return &ep }

func describe(q Query) (guanchao.Scope, error) {
	if len(q.Keys) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := make(map[Key]bool, len(q.Keys))
	for _, k := range q.Keys {
		if k.Product != Gold && k.Product != Brent {
			return guanchao.Scope{}, model.ErrUnsupported
		}
		month, err := time.Parse("200601", k.Month)
		if err != nil || month.Year() == 0 || seen[k] || k.Session != Regular && k.Session != AfterHours {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[k] = true
	}
	return scope, nil
}

// NewClient 只登记本人研究用途。不代为接受协议，不联网。相同客户端每分钟至多一次。
// 使用者须保留发布机关、交易所、年份、资料集与许可声明，跨进程协调请求。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if !cfg.TermsConfirmed {
		return nil, model.ErrUnauthorized
	}
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose,
		Policy: guanchao.HTTPPolicy{MinInterval: time.Minute, MaxConcurrent: 1}}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, opts...)...)
	p := builtin.Bind(Source, model.MethodOnline, fetch)
	if err := guanchao.RegisterFor(c, DailyEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, p, guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetch(ctx context.Context, q Query, cursor string) (guanchao.Page[Report], error) {
	var page guanchao.Page[Report]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: origin + "/v1/DailyMarketReportFut"})
	if err != nil {
		return page, err
	}
	// 11319 日表可能以二进制下载类型交付 JSON。仅此产品接收该类型。
	now, err := quotereport.ReceivedAs(resp, "application/json", "application/octet-stream")
	if err != nil {
		return page, err
	}
	page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &now, Coverage: model.Coverage{Market: scope.Market}}
	err = decode(ctx, resp.Body, q, &page.Result)
	return page, err
}
