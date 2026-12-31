// Package ashareapi 仅访问调用方明确选择的匿名脚本或已获权账户产品，限本人有权进行的非商业研究。
package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const (
	// Source 为 AShareAPI 的公开注册名。
	Source     = "ashareapi"
	origin     = "https://api.ashareapi.com"
	pageLimit  = 30
	dailyLimit = 2000
)

// Product 表示在同一个客户端内明确启用的单项能力。
type Product string

// MainlandQuote 是沪深人民币 A 股单只延迟原报，不能用于核实实时价格或报价年龄。
const MainlandQuote Product = "cn_stock_quote"

// Config 配置可信单跳传输和所选产品。ConfirmedCNY 仅填已核实的在市人民币 A 股。
// 不接收 Key，不自动提额。应用须另行统筹同一出口的不同客户端及进程。
type Config struct {
	Transport    http.RoundTripper `json:"-"`
	Products     []Product
	ConfirmedCNY []model.InstrumentID          `json:"-"`
	Diagnose     func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏所选证券及传输配置。
func (Config) String() string { return "ashareapi.Config" }

// GoString 同样不展开配置。
func (c Config) GoString() string { return c.String() }

// NewClient 只注册明确指定的匿名产品。请求串行，最短间隔 35 秒，最多一次发送。
// 共享同一客户端的 24 小时预算，按每次最多 30 行预留，不重试、不切换来源。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Products) == 0 {
		return nil, model.ErrInvalidRequest
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose,
		MaxResponseBytes: 1 << 20, Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: 35 * time.Second, RequestTimeout: 65 * time.Second}}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, opts...)...)
	p := &provider{gate: make(chan struct{}, 1)}
	for _, product := range cfg.Products {
		switch product {
		case IndexRollingDays:
			if err := p.registerIndexRolling(c); err != nil {
				return nil, err
			}
		case CommodityBar:
			if err := p.registerCommodity(c); err != nil {
				return nil, err
			}
		case OverseasQuote:
			if err := p.registerOverseas(c); err != nil {
				return nil, err
			}
		case MainlandQuote:
			if len(cfg.ConfirmedCNY) == 0 || p.cn != nil {
				return nil, model.ErrInvalidRequest
			}
			p.cn = map[model.InstrumentID]string{}
			for _, id := range cfg.ConfirmedCNY {
				if !ashare.InSHSZRange(id) {
					return nil, model.ErrInvalidRequest
				}
				prefix := "sz"
				if id.Venue == model.VenueXSHG {
					prefix = "sh"
				}
				p.cn[id] = prefix + id.Code
			}
			scopes := []guanchao.Scope{
				{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Granularity: "snapshot"},
				{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Granularity: "snapshot"},
			}
			if err := guanchao.RegisterFor(c, stock.ReportedQuoteEndpoint(), Source, model.MethodOnline, scopes,
				builtin.Bind(Source, model.MethodOnline, p.quote), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
				return nil, err
			}
		case ETFQuote:
			if err := p.registerETFQuote(c); err != nil {
				return nil, err
			}
		case SectorQuote, SectorDaily:
			if err := p.registerSector(c, product); err != nil {
				return nil, err
			}
		case MarketBreadth:
			if err := p.registerBreadth(c); err != nil {
				return nil, err
			}
		case TradeCalendar:
			if err := p.registerTradeCalendar(c); err != nil {
				return nil, err
			}
		default:
			return nil, model.ErrUnsupported
		}
	}
	return c, nil
}

type usage struct {
	at   time.Time
	rows int
}

type provider struct {
	cn    map[model.InstrumentID]string
	gate  chan struct{}
	calls []usage
	retry time.Time
}

func (p *provider) available(now time.Time) error {
	if now.Before(p.retry) {
		return model.ErrRateLimited
	}
	for len(p.calls) > 0 && now.Sub(p.calls[0].at) >= 24*time.Hour {
		p.calls = p.calls[1:]
	}
	n := pageLimit
	for _, c := range p.calls {
		n += c.rows
	}
	if n > dailyLimit {
		return model.ErrQuota
	}
	return nil
}

type envelope struct {
	RangeCapped json.RawMessage `json:"range_capped"`

	OK       *bool             `json:"ok"`
	Endpoint string            `json:"endpoint"`
	Source   string            `json:"source"`
	Tier     string            `json:"tier"`
	Stale    bool              `json:"stale"`
	Age      *int64            `json:"stale_age_s"`
	Degraded bool              `json:"degraded"`
	Reason   string            `json:"reason"`
	Retry    *int64            `json:"retry_after_s"`
	Data     []json.RawMessage `json:"-"` // 仅为本产品明确约定的行数组。
	Received model.Instant     `json:"-"`

	serviceAge, retryAfter *time.Duration
	tables                 [][]json.RawMessage
	badTables              bool
}

func (p *provider) read(ctx context.Context, endpoint string, params url.Values) (envelope, error) {
	var out envelope
	select {
	case p.gate <- struct{}{}:
		defer func() { <-p.gate }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	if err := p.available(time.Now()); err != nil {
		return out, err
	}
	target := origin + "/v1/" + endpoint
	if len(params) > 0 {
		target += "?" + params.Encode()
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: target})
	var detail *guanchao.HTTPError
	if err == nil || errors.As(err, &detail) && detail.Attempts > 0 {
		p.calls = append(p.calls, usage{time.Now(), pageLimit})
	}
	if err != nil {
		return out, err
	}
	received, err := quotereport.Received(resp)
	if err != nil {
		return out, err
	}
	// 交易日历和市场广度的行由 structured 提供，不能用另一列或其它产品的数组替换。
	wire := struct {
		*envelope
		Data       json.RawMessage `json:"data"`
		Structured json.RawMessage `json:"structured"`
		Tables     json.RawMessage `json:"tables"`
	}{envelope: &out}
	if strictjson.DecodeExtensible(resp.Body, &wire) != nil {
		return envelope{}, model.ErrProtocol
	}
	payload := wire.Data
	if endpoint == tradeCalendarPath || endpoint == breadthPath {
		payload = wire.Structured
	}
	var rowsErr error
	if len(payload) != 0 {
		rowsErr = json.Unmarshal(payload, &out.Data)
	}
	// 失败时保留整页预扣。即使响应违规，已确认的超额行也消耗预算。
	charge := &p.calls[len(p.calls)-1]
	// 涨跌分布还会返回多张表。即使摘要重复，也不能假定来源只计一次。
	grouped := 0
	if endpoint == breadthPath && len(wire.Tables) != 0 {
		out.badTables = json.Unmarshal(wire.Tables, &out.tables) != nil
		for _, rows := range out.tables {
			grouped += len(rows)
		}
	}
	total := len(out.Data) + grouped
	charge.rows = max(pageLimit, total)
	// 即使本次未取得记录，也必须执行来源要求的等待窗口。
	out.retryAfter, err = seconds(out.Retry)
	if err != nil {
		return envelope{}, out.rejected(err)
	}
	if out.retryAfter != nil {
		p.retry = received.Time().Add(*out.retryAfter)
	}
	if rowsErr != nil || out.OK == nil {
		return envelope{}, out.rejected(model.ErrProtocol)
	}
	if !*out.OK {
		return envelope{}, out.rejected(model.ErrNotCovered)
	}
	if out.Endpoint != endpoint || out.Tier != "free" || !label.MatchString(out.Source) || out.Data == nil || total > pageLimit {
		return envelope{}, out.rejected(model.ErrProtocol)
	}
	if len(out.Data) == 0 && grouped == 0 && !out.badTables {
		if endpoint == "kline" && out.capped() {
			return envelope{}, out.rejected(model.NewError(model.ErrNotCovered, guanchao.ErrTruncated))
		}
		return envelope{}, out.rejected(model.ErrNotCovered)
	}
	out.serviceAge, err = seconds(out.Age)
	if err != nil {
		return envelope{}, out.rejected(err)
	}
	if !out.badTables && len(out.Data) > 0 {
		charge.rows = total
	}
	out.Received = received
	return out, nil
}

func (e envelope) capped() bool {
	switch string(e.RangeCapped) {
	case "", "false", "null":
		return false
	}
	return true
}

func (e envelope) waiting() bool {
	return e.retryAfter != nil && *e.retryAfter > 0
}

func (e envelope) rateLimited() bool {
	return e.Reason == "rate_limited" || e.Reason == "upstream_rate_limited"
}

type retryAfter time.Duration

func (retryAfter) Error() string { return model.ErrRateLimited.Error() }

// RetryAfter 从单次匿名查询未交付记录的错误中读取来源明确给出的正等待时长。
// 零表示错误中没有该信息。另查已交付行的 RetryAfter 和 HTTP 诊断。
func RetryAfter(err error) time.Duration {
	var delay retryAfter
	errors.As(err, &delay)
	return time.Duration(delay)
}

func (e envelope) limitError(cause error) *model.QueryError {
	if e.waiting() {
		cause = errors.Join(cause, retryAfter(*e.retryAfter))
	}
	return model.NewError(model.ErrRateLimited, cause)
}

// 无法交付原报时，调用方读不到记录上的限流或等待信号，必须随失败原因一并返回。
func (e envelope) rejected(err error) error {
	if err != nil && (e.rateLimited() || e.waiting()) {
		return e.limitError(err)
	}
	return err
}

// 已逐行记录失败却没有可交付的行时，等待信息也不能只留在记录上。
func retainWait[T any](raw envelope, r *model.Result[T]) {
	if r.Completeness != model.Failed || !raw.waiting() {
		return
	}
	for i, f := range r.Failures {
		if f.Err.Kind == model.ErrRateLimited {
			r.Failures[i].Err = raw.limitError(f.Err)
			return
		}
	}
	r.Failures = append(r.Failures, model.Failure{Object: "availability", Coverage: r.Meta.Coverage, Err: raw.limitError(nil)})
}

func seconds(value *int64) (*time.Duration, error) {
	if value == nil {
		return nil, nil
	}
	if *value < 0 || *value > (1<<63-1)/int64(time.Second) {
		return nil, model.ErrProtocol
	}
	d := time.Duration(*value) * time.Second
	return &d, nil
}

// 降级原因可能是上游原文，不能将 URL、请求参数或凭据原样传递。
func safeReason(reason string) string {
	switch reason {
	case "", "rate_limited", "timeout", "source_limited", "upstream_rate_limited", "stale":
		return reason
	default:
		return "other"
	}
}
