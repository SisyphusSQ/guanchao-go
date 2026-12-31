// Package cnb 按公布日读取捷克国家银行外汇市场参考价日表。Source: the CNB。
// 按本人非商业研究使用，保留原报价方向和数量，不提供买卖价或人民币中间价。
package cnb

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 是 CNB 官方 TXT 日表的内置来源名。
	Source = "cnb"
	// Attribution 是使用资料时须保留的来源说明。
	Attribution = "Source: the CNB"
	// Market 表示捷克。
	Market model.Market = "CZ"
	// Counter 是日表的计价币捷克克朗。
	Counter model.Currency = "CZK"
	zone                   = "Europe/Prague"
	origin                 = "https://www.cnb.cz"
	daily                  = origin + "/en/financial-markets/foreign-exchange-market/central-bank-exchange-rate-fixing/central-bank-exchange-rate-fixing/daily.txt"
)

// Config 指定可信的匿名单跳传输。调用方负责释放空闲连接。
type Config struct {
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不展开传输或诊断回调。
func (Config) String() string { return "cnb.Config" }

// GoString 不展开配置。
func (c Config) GoString() string { return c.String() }

// Query 以布拉格公布日为准，一次查询多个不重复的基准币。
// 休息日仍有效的前一张表不构成当日新公布的报价。
type Query struct {
	Date  model.Date
	Bases []model.Currency
}

// Observation 记录日表标注的公布日、年内期号、时区与原价。
// Reference.Quantity 个基准币对应 Reference.Rate 捷克克朗。实际采集见 Result.Meta.Collected。
type Observation struct {
	Date      model.Date
	Issue     int
	Zone      string
	Reference fx.Reference
}

var scope = guanchao.Scope{Market: Market, Granularity: "day"}

func (q Query) describe() (guanchao.Scope, error) {
	if q.Date.Validate() != nil || len(q.Bases) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := map[model.Currency]bool{}
	for _, base := range q.Bases {
		if err := (fx.Pair{Base: base, Counter: Counter}).Validate(); err != nil {
			return guanchao.Scope{}, err
		}
		if seen[base] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[base] = true
	}
	s := scope
	s.Dates = &model.DateRange{Start: q.Date, End: q.Date}
	return s, nil
}

var endpoint = guanchao.NewEndpoint[Query, Observation]("fx.reference", Query.describe)

// ReferenceEndpoint 查询捷克克朗计价的单日参考价。
func ReferenceEndpoint() *guanchao.Endpoint[Query, Observation] { e := *endpoint; return &e }

// NewClient 注册本人非商业研究入口。一次请求取得同一份日表，单并发，
// 发送间隔至少一分钟，无自动重试。按工作日发布节奏使用，不遍历日期。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 1 << 20,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Minute}}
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
	today, err := model.DateAt(time.Now(), zone)
	if err != nil {
		return page, err
	}
	// 捷克、斯洛伐克实际分币前的记录不得标注为 CZK。
	if q.Date < "1993-02-08" || q.Date > today {
		return page, model.NewError(model.ErrNotCovered, fx.ErrDate)
	}
	day, _ := time.Parse(time.DateOnly, string(q.Date))
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: daily + "?date=" + day.Format("02.01.2006")})
	if err != nil {
		return page, err
	}
	kind, params, err := mime.ParseMediaType(resp.ContentType)
	if resp.StatusCode != http.StatusOK || err != nil || kind != "text/plain" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return page, model.ErrProtocol
	}
	now, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &now,
		Coverage: model.Coverage{Market: Market, Dates: &model.DateRange{Start: q.Date, End: q.Date}}}
	err = decode(ctx, q, resp.Body, &page.Result)
	return page, err
}
