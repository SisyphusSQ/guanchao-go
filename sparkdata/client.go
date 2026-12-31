// Package sparkdata 供已获权的本人账户查询智元星火的股票增发及两融原报。
// 仅调用固定的结构化产品，不访问账户管理、模型或购买接口。
package sparkdata

import (
	"context"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Source 是本产品的保留来源名。
const Source = "sparkdata"

const origin = "https://spark-data.cn"
const operation = "StockShareIssuance"
const operations = origin + "/v1/data/operations/"

// Config 只接受持有人提供的账户、实际可用窗口和可信的单跳传输。
// 禁止在传输中重定向、重试或记录认证头、请求和原报。
type Config struct {
	Token     guanchao.TokenSource `json:"-"`
	Windows   []guanchao.HTTPWindow
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不输出账户信息。
func (Config) String() string { return "sparkdata.Config" }

// GoString 不展开传输或回调。
func (c Config) GoString() string { return c.String() }

// NewClient 仅注册单股增发。使用者须已获财务与基本面模块及运行环境权限。
// 每个客户端单并发，保守限制每分钟 20 次，同时执行更紧的账户限制。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	c, err := newClient(cfg, operation, opts...)
	if err != nil {
		return nil, err
	}
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, scope(v))
	}
	if err := guanchao.RegisterFor(c, IssuanceEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func newClient(cfg Config, op string, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Windows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	token := cfg.Token
	h := guanchao.HTTPConfig{
		Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 8 << 20,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MaxAttempts: 1},
		Credentials: func(ctx context.Context, req guanchao.HTTPRequest) (http.Header, error) {
			if req.Method != http.MethodPost || req.URL != operations+op {
				return nil, model.ErrUnauthorized
			}
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"Authorization": {"Bearer " + key}}, nil
		},
	}
	budgets := append([]guanchao.HTTPWindow{{Requests: 20, Period: time.Minute}}, cfg.Windows...)
	options := []guanchao.Option{guanchao.WithHTTP(h), guanchao.WithHTTPQuota(Source, budgets...)}
	return guanchao.NewClient(append(options, opts...)...), nil
}

func stockSymbol(id model.InstrumentID) string {
	switch id.Venue {
	case model.VenueXSHG:
		return id.Code + ".SH"
	case model.VenueXSHE:
		return id.Code + ".SZ"
	default:
		return id.Code + ".BJ"
	}
}
