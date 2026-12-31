package ashareapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// AccountConfig 仅供本人已获权的付费产品。按账号确认使用场景、额度和产品清单。
// Windows 可追加更紧的请求窗口，不代表按条计费的余额或多进程总预算。
// Transport 须可信、单跳，不记录认证头、请求参数或原始响应。
type AccountConfig struct {
	Token     guanchao.TokenSource `json:"-"`
	Products  []Product
	Windows   []guanchao.HTTPWindow
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏账号配置。
func (AccountConfig) String() string { return "ashareapi.AccountConfig" }

// GoString 隐藏调试输出中的账号配置。
func (c AccountConfig) GoString() string { return c.String() }

type account struct {
	gate  chan struct{}
	retry time.Time
}

// NewAccountClient 按已获权清单注册账户产品，不读取环境变量或匿名回退。
// 同一客户端单并发，最多 120 次/分钟。含试用档盘口或板块涨幅榜时统一限制为 30 次/分钟。
// 每次通信只发送一次，不自动购买或重试。
func NewAccountClient(cfg AccountConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Products) == 0 {
		return nil, model.ErrInvalidRequest
	}
	token := cfg.Token
	paths := make(map[string]bool)
	type access struct{ list, detail bool }
	dual := map[string]access{}
	auctionModes := map[string]bool{}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose,
		MaxResponseBytes: 1 << 20, Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Minute / 120},
		Credentials: func(ctx context.Context, r guanchao.HTTPRequest) (http.Header, error) {
			path, query, _ := strings.Cut(r.URL, "?")
			if r.Method != http.MethodGet || !paths[path] {
				return nil, model.ErrUnauthorized
			}
			if path == origin+"/v1/sector" && query != "" {
				return nil, model.ErrUnauthorized
			}
			if modes, both := dual[path]; both {
				params, err := url.ParseQuery(query)
				if err != nil || params.Has("id") && (!modes.detail || params.Has("code")) || !params.Has("id") && (!modes.list || !params.Has("code")) {
					return nil, model.ErrUnauthorized
				}
			}
			if path == origin+"/v1/auction" {
				params, err := url.ParseQuery(query)
				mode := params.Get("mode")
				if err != nil || len(params["mode"]) != 1 || !auctionModes[mode] || params.Has("date") != (mode == "stock-history") {
					return nil, model.ErrUnauthorized
				}
			}
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"Authorization": []string{"Bearer " + key}}, nil
		},
	}
	perMinute := 120
	if slices.Contains(cfg.Products, StockOrderBook) || slices.Contains(cfg.Products, SectorBoard) {
		perMinute = 30
		h.Policy.MinInterval = time.Minute / 30
	}
	limits := append([]guanchao.HTTPWindow{{Requests: perMinute, Period: time.Minute}}, cfg.Windows...)
	options := []guanchao.Option{guanchao.WithHTTP(h), guanchao.WithHTTPQuota(Source, limits...)}
	c := guanchao.NewClient(append(options, opts...)...)
	a := &account{gate: make(chan struct{}, 1)}
	enable := func(endpoint string, detail bool) {
		path := origin + "/v1/" + endpoint
		paths[path] = true
		modes := dual[path]
		if detail {
			modes.detail = true
		} else {
			modes.list = true
		}
		dual[path] = modes
	}
	for _, p := range cfg.Products {
		var err error
		switch p {
		case StockConsensus:
			paths[origin+"/v1/consensus"] = true
			err = a.registerConsensus(c)
		case ResearchLists:
			enable("report", false)
			err = a.registerReports(c)
		case ResearchTexts:
			enable("report", true)
			err = a.registerReportTexts(c)
		case NoticeDetails:
			enable("notice", true)
			err = a.registerNoticeDetails(c)
		case StockNotices:
			enable("notice", false)
			err = a.registerNotices(c)
		case MarketFlash:
			paths[origin+"/v1/flash"] = true
			err = a.registerFlash(c)
		case StockNews:
			paths[origin+"/v1/news"] = true
			err = a.registerNews(c)
		case IndexMinute:
			paths[origin+"/v1/minute"] = true
			err = a.registerIndexMinute(c)
		case LargeTrades:
			paths[origin+"/v1/bigorder-flow"] = true
			err = a.registerLargeTrades(c)
		case OpeningAuction, OpeningHistory, OpeningVolume:
			paths[origin+"/v1/auction"] = true
			auctionModes[auctionMode(p)] = true
			err = a.registerAuction(c, p)
		case ETFMinute:
			paths[origin+"/v1/minute"] = true
			err = a.registerETFMinute(c)
		case SectorBoard:
			paths[origin+"/v1/sector"] = true
			err = a.registerSectorBoard(c)
		case SectorMinute:
			paths[origin+"/v1/minute"] = true
			err = a.registerSectorMinute(c)
		case StockMinute:
			paths[origin+"/v1/minute"] = true
			err = a.registerStockMinute(c)
		case StockOrderBook:
			paths[origin+"/v1/orderbook"] = true
			err = a.registerStockOrderBook(c)
		default:
			return nil, model.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

// AccountDelivery 保留付费产品的供应商标签、采集时间与缓存、降级证据。
// 上游标签不保证唯一发布者，ServiceAge 也不能当作业务时间或传输时延。
type AccountDelivery struct {
	Upstream               string
	Received               model.Instant
	ServiceStale, Degraded bool
	ServiceAge, RetryAfter *time.Duration `json:",omitempty"`
	Reason                 string         `json:",omitempty"`
}

type accountResponse struct {
	AccountDelivery
	Data                    json.RawMessage
	Meta                    json.RawMessage
	Structured, RangeCapped json.RawMessage
}

func (d AccountDelivery) limited() bool {
	return d.Reason == "rate_limited" || d.Reason == "upstream_rate_limited" || d.RetryAfter != nil && *d.RetryAfter > 0
}

// 协议或档位错误不能吞掉同一信封里已确认的限流，否则批量请求会继续派发。
func (d AccountDelivery) rejected(err error) error {
	if d.limited() {
		return model.NewError(model.ErrRateLimited, err)
	}
	return err
}

func (a *account) read(ctx context.Context, endpoint string, params url.Values) (accountResponse, error) {
	var out accountResponse
	select {
	case a.gate <- struct{}{}:
		defer func() { <-a.gate }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	if time.Now().Before(a.retry) {
		return out, model.ErrRateLimited
	}
	target := origin + "/v1/" + endpoint
	if len(params) > 0 {
		target += "?" + params.Encode()
	}
	r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: target, RequireAuth: true})
	if err != nil {
		if r.StatusCode == http.StatusUnprocessableEntity {
			return out, model.NewError(model.ErrInvalidRequest, err)
		}
		return out, err
	}
	out.Received, err = quotereport.Received(r)
	if err != nil {
		return out, err
	}
	var wire struct {
		envelope
		Data       json.RawMessage `json:"data"`
		Meta       json.RawMessage `json:"meta"`
		Structured json.RawMessage `json:"structured"`
	}
	if strictjson.DecodeExtensible(r.Body, &wire) != nil {
		return out, model.ErrProtocol
	}
	out.Reason = safeReason(wire.Reason)
	out.RetryAfter, err = seconds(wire.Retry)
	if err != nil {
		return out, out.rejected(err)
	}
	if out.RetryAfter != nil {
		a.retry = out.Received.Time().Add(*out.RetryAfter)
	}
	// 失败时来源可能省略产品信息，但不能把明确错源或错档位的空响应
	// 当作普通缺报，否则多证券请求还会继续消费下一只的账户额度。
	if wire.OK == nil || wire.Endpoint != "" && wire.Endpoint != endpoint || wire.Tier != strings.TrimSpace(wire.Tier) || strings.EqualFold(wire.Tier, "free") {
		return out, out.rejected(model.ErrProtocol)
	}
	if (endpoint == "report" || endpoint == "consensus") && (strings.EqualFold(wire.Tier, "trial") || strings.EqualFold(wire.Tier, "standard")) {
		return out, out.rejected(model.ErrUnauthorized)
	}
	if (endpoint == "notice" || endpoint == "minute" || endpoint == "flash") && strings.EqualFold(wire.Tier, "trial") {
		return out, out.rejected(model.ErrUnauthorized)
	}
	if endpoint == "bigorder-flow" {
		switch strings.ToLower(wire.Tier) {
		case "trial", "standard", "pro", "professional":
			return out, out.rejected(model.ErrUnauthorized)
		}
	}
	if endpoint == "auction" && (strings.EqualFold(wire.Tier, "trial") || strings.EqualFold(wire.Tier, "standard")) {
		return out, out.rejected(model.ErrUnauthorized)
	}
	// 板块榜只接受独立的结构化列，不用正文或另一个产品的列替代。
	payload := wire.Data
	if endpoint == "sector" {
		payload = wire.Structured
	}
	if *wire.OK && (wire.Endpoint == "" || wire.Tier == "" || !label.MatchString(wire.Source) || len(payload) == 0) {
		return out, out.rejected(model.ErrProtocol)
	}
	if !*wire.OK || string(payload) == "null" {
		return out, out.rejected(model.ErrNotCovered)
	}
	out.ServiceAge, err = seconds(wire.Age)
	if err != nil {
		return out, out.rejected(err)
	}
	out.Upstream, out.ServiceStale, out.Degraded = wire.Source, wire.Stale, wire.Degraded
	if endpoint == "sector" {
		out.Structured, out.RangeCapped = wire.Structured, wire.RangeCapped
	} else {
		out.Data, out.Meta = wire.Data, wire.Meta
	}
	return out, nil
}
