// Package massive 读取本人持有相应权限的 Massive 美国商品期货合约资料和场次原报。
// 使用者须另核交易所非展示授权。客户端不代签、开通、购买、转发或保存数据。
package massive

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Source 是 Massive 在 SDK 的来源标识。
const Source = "massive"
const origin = "https://api.massive.com"
const base = origin + "/futures/v1/"

// Product 分开核实合约名录和报价产品。
type Product string

const (
	Contracts Product     = "contracts"
	Sessions  Product     = "aggs"
	COMEX     model.Venue = "XCEC"
	NYMEX     model.Venue = "XNYM"
)

// Grant 表示本人已核实 Massive 指定产品和市场的非商业研究、获取和留存范围。
// CMENonDisplay 表示本人已另行确认 CME 直接许可覆盖这项非展示用途。
type Grant struct {
	Product       Product
	Venue         model.Venue
	CMENonDisplay bool
}

// Config 的所有授权共用相同的允许环境、账户和预算。若各项权限不同，应分别限定。
// Environments 只列获准的运行方式。Windows 可叠加更紧的账户限制。
// Token 在请求出站前读取。Transport 必须是受信任且不记录凭据的单跳传输。
type Config struct {
	Grants       []Grant
	Environments guanchao.Environment
	Windows      []guanchao.HTTPWindow
	Token        guanchao.TokenSource          `json:"-"`
	Transport    http.RoundTripper             `json:"-"`
	Diagnose     func(guanchao.HTTPDiagnostic) `json:"-"`
}

func (Config) String() string     { return "massive.Config" }
func (c Config) GoString() string { return c.String() }

// NewClient 只注册调用方逐项指定的权限。两个产品共用单并发、每分钟五次的滑动窗口。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if len(cfg.Grants) == 0 || cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	allowed := make(map[Product]bool)
	token := cfg.Token
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose,
		MaxResponseBytes: 1 << 20, Policy: guanchao.HTTPPolicy{MaxConcurrent: 1},
		Credentials: func(ctx context.Context, req guanchao.HTTPRequest) (http.Header, error) {
			path, _, _ := strings.Cut(req.URL, "?")
			if req.Method != http.MethodGet || !(allowed[Contracts] && path == base+"contracts" || allowed[Sessions] && strings.HasPrefix(path, base+"aggs/")) {
				return nil, model.ErrUnauthorized
			}
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"Authorization": {"Bearer " + key}}, nil
		},
	}
	windows := append([]guanchao.HTTPWindow{{Period: time.Minute, Requests: 5}}, cfg.Windows...)
	options := []guanchao.Option{guanchao.WithHTTP(h), guanchao.WithHTTPQuota(Source, windows...)}
	c := guanchao.NewClient(append(options, opts...)...)
	for _, g := range cfg.Grants {
		if !g.CMENonDisplay {
			return nil, model.ErrUnauthorized
		}
		if g.Venue != COMEX && g.Venue != NYMEX {
			return nil, model.ErrUnsupported
		}
		allowed[g.Product] = true
		scopes := []guanchao.Scope{scope(g.Venue)}
		var err error
		switch g.Product {
		case Contracts:
			err = guanchao.RegisterFor(c, ContractEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, contract), cfg.Environments)
		case Sessions:
			err = guanchao.RegisterFor(c, SessionEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, session), cfg.Environments)
		default:
			return nil, model.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

func scope(venue model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: "US", Venue: venue, Asset: model.AssetFuture, Granularity: "day"}
}

type response struct {
	Status  string            `json:"status"`
	Next    string            `json:"next_url"`
	Results []json.RawMessage `json:"results"`
}

func fail[T any](p *model.Result[T], field string, kind model.ErrorKind) {
	p.Completeness = model.Partial
	p.Failures = append(p.Failures, model.Failure{Object: field, Coverage: p.Meta.Coverage, Err: model.NewError(kind, nil)})
}

// one 只发单次指定合约请求。分页链接可能带凭据，既不返回也不自动跟随。
func one[T any](ctx context.Context, cursor, path string, params url.Values, date model.Date,
	parse func(json.RawMessage, *model.Result[T], bool) (T, error)) (guanchao.Page[T], error) {
	var p guanchao.Page[T]
	if cursor != "" {
		return p, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: base + path + "?" + params.Encode(), RequireAuth: true})
	if err != nil {
		return p, err
	}
	received, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return p, err
	}
	var data response
	if strictjson.DecodeExtensible(resp.Body, &data) != nil {
		return p, model.ErrProtocol
	}
	switch data.Status {
	case "OK":
	case "DELAYED":
		if path == "contracts" {
			return p, model.ErrProtocol
		}
	case "NOT_AUTHORIZED":
		return p, model.ErrUnauthorized
	default:
		return p, model.ErrProtocol
	}
	if data.Results == nil {
		return p, model.ErrProtocol
	}
	r := &p.Result
	r.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &received,
		Coverage: model.Coverage{Market: "US", Dates: &model.DateRange{Start: date, End: date}}}
	r.Completeness = model.Complete
	if data.Next != "" {
		r.Completeness = model.Partial
		r.Failures = append(r.Failures, model.Failure{Object: "next_url", Coverage: r.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)})
	}
	switch len(data.Results) {
	case 0:
		// 按公开契约，无交易可能没有场次行。不能据此断定没有交易或数据完整。
		fail(r, "results", model.ErrNotCovered)
		r.Completeness = model.Failed
		return p, nil
	case 1:
	default:
		return guanchao.Page[T]{}, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
	}
	item, err := parse(data.Results[0], r, data.Status == "DELAYED")
	if err != nil {
		return guanchao.Page[T]{}, err
	}
	r.Records = []model.Record[T]{{Value: item}}
	return p, nil
}
