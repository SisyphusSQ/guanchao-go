// Package hscloud 为持有恒生 LIGHT 云 896 授权和响应契约的使用者构造公告请求。
// SDK 不代注册、不代接受条款，不猜测服务信封，不跟随公告或下载地址。
package hscloud

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/approval"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Source 是 LIGHT 云 896 的来源标识。
const Source = "hscloud"
const origin = "https://open.hscloud.cn"
const base = origin + "/gildataastock/v1/astockinfo/"

// Product 区分单券与沪深目录、文本和下载地址，不包含文件站的读取许可。
type Product string

const (
	Originals Product = "as_stockannori"
	// MarketOriginals 仅为 SDK 内的独立授权标识。请求同一接口时显式省略 secu_code。
	MarketOriginals Product = "as_stockannori.sh_sz"
	Texts           Product = "as_stockannoritxt"
	Locations       Product = "as_stockannoriurl"
)

// Grant 表明持有人已逐项确认产品、场所、个人研究及所列使用环境。
// MarketOriginals 须单独核准沪深两地，Venue 留空。其余授权每次只指定一个场所。
type Grant struct {
	Product Product
	Venue   model.Venue
}

// Decoder 按持有人已核实的响应契约检查媒体类型、业务状态和字段编码，
// 只将成功响应映射为官方字段名和无损字符串。不得经过二进制浮点转换编号。
// 确认缺报用空切片，未识别协议用错误，拒权或限流等返回对应的 model 错误。
// 响应可能含正文或临时签名，不可记录。SDK 不会提供猜测信封的默认解码。
type Decoder func(context.Context, Product, gc.HTTPResponse) ([]map[string]string, error)

// Authorize 在发请求前核对账户、产品、用途和剩余预算。MarketOriginals 必须
// 明确批准跨沪深查询，此时 Reference 为零值。Originals 仅有单券 Stock。
// 原件申请还须按 Reference、渠道版本和分件逐一批准。返回非空错误即停止。
type Authorize func(context.Context, Product, Reference, *content.Resource) error

// Config 只用于一个获权账户。三个端点在同一客户端共享频率窗口。
// 月流量、其他进程、不同客户端和文件站的预算须由持有人统一扣减。
// Token 从调用方取得已授权的 Bearer 令牌。Transport 和回调必须受信任且并发安全。
type Config struct {
	Grants           []Grant
	Environments     gc.Environment
	Windows          []gc.HTTPWindow
	MaxResponseBytes int64
	Authorize        Authorize
	Decode           Decoder
	Token            gc.TokenSource
	Transport        http.RoundTripper
}

func (Config) String() string     { return "hscloud.Config" }
func (c Config) GoString() string { return c.String() }

type provider struct {
	permit Authorize
	decode Decoder
}

func scope(v model.Venue, grain string) gc.Scope {
	return gc.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: grain}
}

// NewClient 只登记列明的产品与环境。不会读取令牌或发送请求。
func NewClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	if cfg.Transport == nil || cfg.Decode == nil || cfg.Authorize == nil || len(cfg.Grants) == 0 || len(cfg.Windows) == 0 || cfg.MaxResponseBytes <= 0 {
		return nil, model.ErrInvalidRequest
	}
	p := provider{cfg.Authorize, cfg.Decode}
	allow := map[Product]bool{}
	token := cfg.Token
	h := gc.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport,
		MaxResponseBytes: cfg.MaxResponseBytes, Policy: gc.HTTPPolicy{MaxConcurrent: 1},
		Credentials: func(ctx context.Context, r gc.HTTPRequest) (http.Header, error) {
			if r.Method != http.MethodGet || !allow[requestProduct(r.URL)] {
				return nil, model.ErrUnauthorized
			}
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"Authorization": {"Bearer " + key}}, nil
		}}
	options := []gc.Option{gc.WithHTTP(h), gc.WithHTTPQuota(Source, cfg.Windows...)}
	c := gc.NewClient(append(options, opts...)...)
	for _, g := range cfg.Grants {
		if g.Product == MarketOriginals {
			if g.Venue != "" {
				return nil, model.ErrInvalidRequest
			}
		} else if g.Venue != model.VenueXSHG && g.Venue != model.VenueXSHE {
			return nil, model.ErrUnsupported
		}
		allow[g.Product] = true
		var err error
		switch g.Product {
		case MarketOriginals:
			err = gc.RegisterFor(c, MarketEndpoint(), Source, model.MethodOnline, []gc.Scope{scope("", "day")}, builtin.Bind(Source, model.MethodOnline, p.market), cfg.Environments)
		case Originals:
			err = gc.RegisterFor(c, DirectoryEndpoint(), Source, model.MethodOnline, []gc.Scope{scope(g.Venue, "day")}, builtin.Bind(Source, model.MethodOnline, p.directory), cfg.Environments)
		case Texts:
			err = gc.RegisterFor(c, TextEndpoint(), Source, model.MethodOnline, []gc.Scope{scope(g.Venue, "event")}, builtin.Bind(Source, model.MethodOnline, p.text), cfg.Environments)
		case Locations:
			err = gc.RegisterFor(c, LocationEndpoint(), Source, model.MethodOnline, []gc.Scope{scope(g.Venue, "event")}, builtin.Bind(Source, model.MethodOnline, p.location), cfg.Environments)
		default:
			return nil, model.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

// 在取令牌时按真实地址复核，同一接口下无代码与空代码不能互换。
func requestProduct(raw string) Product {
	path, query, _ := strings.Cut(raw, "?")
	switch path {
	case base + string(Originals):
		values, err := url.ParseQuery(query)
		if err != nil {
			return ""
		}
		if !values.Has("secu_code") {
			return MarketOriginals
		}
		if len(values["secu_code"]) == 1 && values.Get("secu_code") != "" {
			return Originals
		}
	case base + string(Texts):
		return Texts
	case base + string(Locations):
		return Locations
	}
	return ""
}

func publicError(ctx context.Context, err error, fallback model.ErrorKind) error {
	return approval.Check(ctx, err, fallback, model.ErrUnauthorized, model.ErrQuota, model.ErrRateLimited, model.ErrCanceled,
		model.ErrTimeout, model.ErrNotCovered, model.ErrUnsupported, model.ErrProtocol, model.ErrParse, model.ErrData)
}

func (p provider) read(ctx context.Context, product Product, ref Reference, r *content.Resource, params url.Values, meta *model.Provenance) ([]map[string]string, error) {
	if r != nil {
		snapshot := *r
		snapshot.Origin = r.Origin.Clone()
		r = &snapshot
	}
	err := p.permit(ctx, product, ref, r)
	if err := publicError(ctx, err, model.ErrUnauthorized); err != nil {
		return nil, err
	}
	endpoint := product
	if product == MarketOriginals {
		endpoint = Originals
	}
	resp, err := gc.DoHTTP(ctx, gc.HTTPRequest{Method: http.MethodGet, URL: base + string(endpoint) + "?" + params.Encode(), RequireAuth: true})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, model.ErrProtocol
	}
	received, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	rows, err := p.decode(ctx, product, resp)
	if err := publicError(ctx, err, model.ErrProtocol); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, model.ErrProtocol
	}
	*meta = model.Provenance{Source: Source, Method: model.MethodOnline, Collected: &received,
		Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: model.MarketCN}}
	return rows, nil
}

// 896 没有明示公告版次或完整性标志，不能把有记录的响应当作整批可信快照。
func missing[T any](r *model.Result[T], key string, kind model.ErrorKind, cause error) {
	r.Completeness = model.Partial
	r.Failures = append(r.Failures, model.Failure{Object: key, Err: model.NewError(kind, cause), Coverage: r.Meta.Coverage})
	if len(r.Records) == 0 {
		r.Completeness = model.Failed
	}
}
