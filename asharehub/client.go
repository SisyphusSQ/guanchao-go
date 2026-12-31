// Package asharehub 读取本人已获权的 AShareHub V2 原报，不补造历史披露或版本关系。
package asharehub

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/tradereport"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 是 AShareHub 的独立来源标识。
	Source = "asharehub"
	origin = "https://asharehub.com"
)

// Product 分别声明本账号已核对许可和运行环境的产品。
type Product string

const (
	// TopList 为股票龙虎榜统计，不能代替席位或完整披露。
	TopList Product = "top-list"
	// TopInst 为上榜的营业部与机构席位明细。
	TopInst Product = "top-inst"
	// BlockTrades 为大宗交易当日披露原报。
	BlockTrades Product = "block-trade"
)

const (
	// InstitutionalSurveys 按接待日查活动。
	InstitutionalSurveys Product = "institutional-surveys"
	// SurveyParticipants 查单次原报关联的参与记录。
	SurveyParticipants Product = "survey-participants"
)

func (p Product) url() string {
	switch p {
	case ShanghaiBasket:
		return origin + "/v2/etf/basket/sh"
	case ShenzhenBasket:
		return origin + "/v2/etf/basket/sz"
	case TopList, TopInst, BlockTrades:
		return origin + "/v2/market/" + string(p)
	default:
		return origin + "/v2/research/" + string(p)
	}
}

// Config 的 Token 为本人专用 API Key。只传已核权的产品，正文阅读另选。
// Transport 须可信、单跳且不记录请求或原文。Windows 只能收紧共享上限。
type Config struct {
	Token        guanchao.TokenSource `json:"-"`
	Products     []Product
	AllowMinutes bool
	Windows      []guanchao.HTTPWindow
	Transport    http.RoundTripper             `json:"-"`
	Diagnose     func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不输出账户配置。
func (Config) String() string { return "asharehub.Config" }

// GoString 不展开凭据。
func (c Config) GoString() string { return c.String() }

// NewClient 将明确选用的同账号产品限制在单并发和滚动 24 小时共 100 次。
// 不读环境变量，不自动试用、切换套餐或重试。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Products) == 0 {
		return nil, model.ErrInvalidRequest
	}
	allowed := make(map[string]Product)
	token, minutes := cfg.Token, cfg.AllowMinutes
	httpCfg := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose,
		MaxResponseBytes: 4 << 20, Policy: guanchao.HTTPPolicy{MaxConcurrent: 1},
		Credentials: func(ctx context.Context, req guanchao.HTTPRequest) (http.Header, error) {
			path, query, _ := strings.Cut(req.URL, "?")
			product, ok := allowed[path]
			params, err := url.ParseQuery(query)
			if req.Method != http.MethodGet || !ok || err != nil || params.Has("include_content") && (!minutes || product != InstitutionalSurveys) {
				return nil, model.ErrUnauthorized
			}
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			return http.Header{"X-Api-Key": {key}}, nil
		},
	}
	limits := append([]guanchao.HTTPWindow{{Requests: 100, Period: 24 * time.Hour}}, cfg.Windows...)
	options := []guanchao.Option{guanchao.WithHTTP(httpCfg), guanchao.WithHTTPQuota(Source, limits...)}
	c := guanchao.NewClient(append(options, opts...)...)
	for _, p := range cfg.Products {
		var err error
		switch p {
		case TopList:
			err = register(c, flow.ReportedListingEndpoint(), tradereport.Listings(Source, TopList.url()))
		case BlockTrades:
			err = register(c, flow.ReportedBlockEndpoint(), tradereport.Blocks(Source, BlockTrades.url()))
		case TopInst:
			err = register(c, flow.ReportedSeatEndpoint(), tradereport.Seats(Source, TopInst.url()))
		case InstitutionalSurveys:
			err = register(c, SurveyEndpoint(), func(ctx context.Context, q SurveyQuery, cursor string) (guanchao.Page[Survey], error) {
				if q.IncludeContent && !minutes {
					return guanchao.Page[Survey]{}, model.NewError(model.ErrUnauthorized, guanchao.ErrPermissionDenied)
				}
				return q.fetch(ctx, cursor)
			})
		case ShanghaiBasket, ShenzhenBasket:
			err = registerBasket(c, p)
		case SurveyParticipants:
			err = register(c, ParticipantEndpoint(), func(ctx context.Context, q ParticipantQuery, cursor string) (guanchao.Page[Participant], error) {
				return q.fetch(ctx, cursor)
			})
		default:
			return nil, model.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
		allowed[p.url()] = p
	}
	return c, nil
}

func stockScope(v model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "day"}
}

func register[Q, T any](c *guanchao.Client, ep *guanchao.Endpoint[Q, T], fetch func(context.Context, Q, string) (guanchao.Page[T], error)) error {
	scopes := []guanchao.Scope{stockScope(model.VenueXSHG), stockScope(model.VenueXSHE)}
	return guanchao.RegisterFor(c, ep, Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

// DayQuery 只查已核身份、场所的沪深单只 A 股。MaxPages 是正整数请求预算。
type DayQuery struct {
	ID              model.InstrumentID
	Day             model.Date
	Limit, MaxPages int
}

func (q DayQuery) scope(maxRows int) (guanchao.Scope, error) {
	if q.ID.Validate() != nil || q.Day.Validate() != nil || q.Limit < 1 || q.Limit > maxRows || q.MaxPages < 1 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !ashare.InSHSZRange(q.ID) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	today, err := model.DateAt(time.Now(), "Asia/Shanghai")
	if err != nil || q.Day > today {
		return guanchao.Scope{}, model.ErrNotCovered
	}
	s := stockScope(q.ID.Venue)
	s.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return s, nil
}

func (q DayQuery) symbol() string {
	if q.ID.Venue == model.VenueXSHE {
		return q.ID.Code + ".SZ"
	}
	return q.ID.Code + ".SH"
}

func (q DayQuery) date() string { return strings.ReplaceAll(string(q.Day), "-", "") }
