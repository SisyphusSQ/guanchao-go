// Package tickflow 供获权个人直连 TickFlow 免费服务，研究沪深北股票与指数目录、指数日线、人民币 A 股日周月原价和指定港美股票日收盘。
// 查询须声明 admission.PersonalResearch。不得用本客户端对第三方提供原始行情服务。
package tickflow

import (
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const (
	// Source 是免费研究接口的内置来源名。
	Source = builtin.TickFlow
	// Version 标识未复权字段口径，不能用于确定历史数据在某个时点是否已发布。
	Version = "tickflow-v1.none"
	origin  = "https://free-api.tickflow.org"
	zone    = "Asia/Shanghai"
)

// Config 仅接收调用方可信的单跳传输，不读账号或令牌。
// ConfirmedCNY 是已独立核实证券类型、上市区间和人民币币种的沪深 A 股。
type Config struct {
	Transport    http.RoundTripper    `json:"-"`
	ConfirmedCNY []model.InstrumentID `json:"-"`
	Policy       guanchao.HTTPPolicy
	Diagnose     func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不展开传输、回调和所选证券。
func (Config) String() string { return "tickflow.Config" }

// GoString 防止调试输出展开配置。
func (c Config) GoString() string { return c.String() }

type provider struct {
	beijing  *BeijingSeries
	symbols  map[model.InstrumentID]string
	location *time.Location
}

// NewClient 注册 stock.daily 和 stock.bars。按客户端共享一秒最短发送间隔和单并发，
// 不重试。共享出口的调用者还应自行遵守服务端按 IP 计算的总上限。
// 在个人服务器定时调用同样限本人非商业研究，原生周月线只接受完整历史自然周期。
func NewClient(config Config, options ...guanchao.Option) (*guanchao.Client, error) {
	if len(config.ConfirmedCNY) == 0 {
		return nil, model.ErrInvalidRequest
	}
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	p := provider{symbols: make(map[model.InstrumentID]string), location: loc}
	for _, id := range config.ConfirmedCNY {
		if !ashare.InSHSZRange(id) {
			return nil, model.ErrInvalidRequest
		}
		suffix := ".SZ"
		if id.Venue == model.VenueXSHG {
			suffix = ".SH"
		}
		p.symbols[id] = id.Code + suffix
	}
	env := guanchao.Local | guanchao.Server | guanchao.Scheduled
	daily := scopes(stock.Day)
	if err := guanchao.RegisterFor(c, stock.DailyEndpoint(), Source, model.MethodOnline, daily,
		builtin.Bind(Source, model.MethodOnline, p.daily), env); err != nil {
		return nil, err
	}
	bars := scopes(stock.Week, stock.Month)
	if err := guanchao.RegisterFor(c, stock.BarEndpoint(), Source, model.MethodOnline, bars, builtin.Bind(Source, model.MethodOnline, p.bars), env); err != nil {
		return nil, err
	}
	return c, nil
}

func scopes(periods ...stock.Period) []guanchao.Scope {
	var out []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		for _, p := range periods {
			out = append(out, guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: string(p)})
		}
	}
	return out
}

func httpClient(transport http.RoundTripper, policy guanchao.HTTPPolicy, diagnose func(guanchao.HTTPDiagnostic), options []guanchao.Option) (*guanchao.Client, error) {
	if transport == nil || policy.MinInterval < 0 || policy.MaxConcurrent < 0 ||
		policy.MaxAttempts < 0 || policy.MaxAttempts > 1 || policy.RequestTimeout < 0 || policy.AttemptTimeout < 0 || policy.Backoff < 0 {
		return nil, model.ErrInvalidRequest
	}
	policy.MinInterval = max(policy.MinInterval, time.Second)
	policy.MaxConcurrent = 1
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: transport, Policy: policy, Diagnose: diagnose}
	return guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, options...)...), nil
}
