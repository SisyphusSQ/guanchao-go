// Package longbridge 适配 Longbridge OpenAPI 沪深 A 股未复权历史日线。
// 公开路径仍待准入。仅使用应用显式提供的 OAuth 访问令牌，不代办授权或刷新。
package longbridge

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const (
	// Source 为内置在线来源。
	Source        = "longbridge"
	historyPath   = "/v1/quote/history-candlesticks"
	versionPrefix = "longbridge-v1."
	limit         = 1000
	zone          = "Asia/Shanghai"
)

// Region 必须与授权的固定目标相符，不按网络环境切换。
type Region string

const (
	// Global 使用官方 .com 生产域名。
	Global Region = "global"
	// Mainland 使用官方 .cn 生产域名。
	Mainland Region = "mainland"
)

// Specification 是持有人逐标的确认的同一口径和已定稿历史区间。
// Evidence 为可公开的规格版本标识。VolumeUnit 为手时必须指定 SharesPerLot。
type Specification struct {
	ID                                model.InstrumentID
	FinalDates                        model.DateRange
	Currency                          model.Currency
	PriceUnit, VolumeUnit, AmountUnit model.Unit
	SharesPerLot                      int64
	Evidence                          string
}

// Config 为一个账户绑定固定区域、可信单跳传输、OAuth 凭据回调和已核定规格。
// Token 返回不带 Bearer 前缀的有效令牌。所有回调须可并发调用。Observe 默认为 nil。
// PageDays 为每段的自然日数，零值取 1000。Policy 只能收紧来源限频，不自动重试。
type Config struct {
	Region         Region
	Transport      http.RoundTripper                     `json:"-"`
	Token          func(context.Context) (string, error) `json:"-"`
	Specifications []Specification                       `json:"-"`
	PageDays       int
	Policy         guanchao.HTTPPolicy
	Diagnose       func(guanchao.HTTPDiagnostic) `json:"-"`
	Observe        func(Observation)             `json:"-"`
}

// String 隐藏账户、连接和核验信息。
func (Config) String() string { return "longbridge.Config" }

// GoString 避免调试格式展开配置。
func (c Config) GoString() string { return c.String() }

// Observation 仅供获准的本机逐条核对。Timestamp 是来源 Unix 秒原文。
// 每个字段都是已经通过格式检查的值，不含认证、原始响应或上游错误文本。
type Observation struct {
	ID                                                  model.InstrumentID `json:"-"`
	Date                                                model.Date         `json:"-"`
	Page, Row                                           int                `json:"-"`
	Timestamp, Open, High, Low, Close, Volume, Turnover string             `json:"-"`
}

// String 不回显核对值。
func (Observation) String() string { return "longbridge.Observation" }

// GoString 避免调试格式展开核对数据。
func (o Observation) GoString() string { return o.String() }

var (
	// ErrUnits 表示没有可用于该证券的单位与定稿依据，或所给规格矛盾。
	ErrUnits = errors.New("missing or invalid daily specification")
	evidence = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,49}$`)
	bearer   = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)
	digits   = regexp.MustCompile(`^[0-9]+$`)
)

// NewClient 创建客户端并注册 stock.DailyEndpoint。可另行注册其他来源。
// 构造时不读取令牌、不发请求。相同来源的重复 HTTP 配置会使统一传输拒绝发送。
func NewClient(config Config, options ...guanchao.Option) (*guanchao.Client, error) {
	p, h, err := configure(config)
	if err != nil {
		return nil, err
	}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, options...)...)
	scopes := []guanchao.Scope{
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Granularity: "day"},
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Granularity: "day"},
	}
	if err := guanchao.Register(c, stock.DailyEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, p.fetch)); err != nil {
		return nil, err
	}
	return c, nil
}

type provider struct {
	url     string
	days    int
	specs   map[model.InstrumentID]Specification
	observe func(Observation)
}

func configure(c Config) (provider, guanchao.HTTPConfig, error) {
	var origin string
	switch c.Region {
	case Global:
		origin = "https://openapi.longbridge.com"
	case Mainland:
		origin = "https://openapi.longbridge.cn"
	default:
		return provider{}, guanchao.HTTPConfig{}, model.ErrInvalidRequest
	}
	policy := c.Policy
	if c.Transport == nil || c.PageDays < 0 || c.PageDays > limit || policy.MaxConcurrent < 0 || policy.MaxAttempts < 0 ||
		policy.MaxAttempts > 1 || policy.MinInterval < 0 || policy.AttemptTimeout < 0 || policy.RequestTimeout < 0 || policy.Backoff < 0 {
		return provider{}, guanchao.HTTPConfig{}, model.ErrInvalidRequest
	}
	if c.PageDays == 0 {
		c.PageDays = limit
	}
	// 历史 K 线 60 次/30 秒，保守地均摊到每次发送。行情总并发至多 5。
	policy.MinInterval = max(policy.MinInterval, 500*time.Millisecond)
	if policy.MaxConcurrent == 0 || policy.MaxConcurrent > 5 {
		policy.MaxConcurrent = 5
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: c.Transport, Policy: policy, Diagnose: c.Diagnose}
	p := provider{url: origin + historyPath, days: c.PageDays, specs: make(map[model.InstrumentID]Specification), observe: c.Observe}
	for _, s := range c.Specifications {
		if _, dup := p.specs[s.ID]; dup || s.Validate() != nil {
			return provider{}, guanchao.HTTPConfig{}, model.NewError(model.ErrInvalidRequest, ErrUnits)
		}
		p.specs[s.ID] = s
	}
	if token := c.Token; token != nil {
		h.Credentials = func(ctx context.Context, req guanchao.HTTPRequest) (http.Header, error) {
			if req.Method != http.MethodPost || req.URL != p.url {
				return nil, model.ErrUnauthorized
			}
			v, err := token(ctx)
			if err != nil {
				return nil, err
			}
			if !bearer.MatchString(v) {
				return nil, model.ErrUnauthorized
			}
			return http.Header{"Authorization": {"Bearer " + v}}, nil
		}
	}
	return p, h, nil
}

// Version 返回与日线记录一致的接口及规格版本标识。使用前应先校验规格。
func (s Specification) Version() string { return versionPrefix + s.Evidence }

// Validate 检查规格是否与适配器兼容，不验证账户、实际单位或权限。
func (s Specification) Validate() error {
	if symbol(s.ID) == "" || !evidence.MatchString(s.Evidence) || s.FinalDates.Validate() != nil || s.FinalDates.Start < "1999-11-01" ||
		s.Currency != model.CurrencyCNY || (s.PriceUnit != model.UnitCurrency && s.PriceUnit != model.UnitCent) ||
		(s.AmountUnit != model.UnitCurrency && s.AmountUnit != model.UnitTenThousand && s.AmountUnit != model.UnitCent) {
		return ErrUnits
	}
	if (s.VolumeUnit == model.UnitShare && s.SharesPerLot == 0) || (s.VolumeUnit == model.UnitLot && s.SharesPerLot > 0) {
		return nil
	}
	return ErrUnits
}

func symbol(id model.InstrumentID) string {
	if !ashare.InSHSZRange(id) {
		return ""
	}
	if id.Venue == model.VenueXSHG {
		return id.Code + ".SH"
	}
	return id.Code + ".SZ"
}
