package tickflow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

const (
	// QuoteVersion 标识 REST 报价协议，与推送和历史行情分开。
	QuoteVersion    = "tickflow-v1.quotes"
	quoteOrigin     = "https://api.tickflow.org"
	quotePath       = quoteOrigin + "/v1/quotes?symbols="
	marketQuotePath = quoteOrigin + "/v1/quotes?universes=CN_Equity_A"
)

// QuoteConfig 仅用于账号 REST 报价。ConfirmedCNY 列出已核实人民币股票及本人产品权限的标的。
// VolumeUnit 和 AmountUnit 按该账户和 REST 产品单独核实，留空时只保留原数。
type QuoteConfig struct {
	Token                  guanchao.TokenSource `json:"-"`
	Transport              http.RoundTripper    `json:"-"`
	ConfirmedCNY           []model.InstrumentID `json:"-"`
	VolumeUnit, AmountUnit model.Unit
	Diagnose               func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏凭据、传输和证券。
func (QuoteConfig) String() string { return "tickflow.QuoteConfig" }

// GoString 不展开请求配置。
func (c QuoteConfig) GoString() string { return c.String() }

// NewQuoteClient 注册受账号及市场权益约束的单券与批量 REST 报价。不读取环境变量，不自动开通。
// 单并发，每分钟至多十次，一次至多五只，使用者须与该账号的其他客户端合计。
func NewQuoteClient(cfg QuoteConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	return newQuoteClient(cfg, 0, opts)
}

// MarketQuoteConfig 只用于拥有沪深北 A 股整池查询权的本人账户。
// ConfirmedCNY 是允许解释为人民币股票的标的，不能限制上游整池交付。
// MinInterval 按账号实际剩余频率给出，客户端还会保留至少六秒的间隔。
type MarketQuoteConfig struct {
	QuoteConfig
	ConfirmedPool bool
	MinInterval   time.Duration
}

// NewMarketQuoteClient 只注册 CN_Equity_A 全量 REST 端点，不自动切换为逐券请求。
func NewMarketQuoteClient(cfg MarketQuoteConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	if !cfg.ConfirmedPool {
		return nil, model.ErrUnauthorized
	}
	if cfg.MinInterval <= 0 {
		return nil, model.ErrInvalidRequest
	}
	return newQuoteClient(cfg.QuoteConfig, cfg.MinInterval, opts)
}

func newQuoteClient(cfg QuoteConfig, marketInterval time.Duration, opts []guanchao.Option) (*guanchao.Client, error) {
	p := quoteProvider{units: realtime.Units{Volume: cfg.VolumeUnit, Amount: cfg.AmountUnit}}
	if cfg.Transport == nil || p.units.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	symbols, scopes, err := stockSymbols(cfg.ConfirmedCNY, "snapshot")
	if err != nil {
		return nil, err
	}
	p.symbols = symbols
	market := marketInterval > 0
	c := newRESTClient(cfg, marketInterval, opts)
	scope := guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}
	if market {
		if err := guanchao.RegisterFor(c, stock.ReportedMarketEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope},
			builtin.Bind(Source, model.MethodOnline, p.market), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
			return nil, err
		}
		return c, nil
	}
	if err := guanchao.RegisterFor(c, stock.ReportedQuoteEndpoint(), Source, model.MethodOnline, scopes,
		builtin.Bind(Source, model.MethodOnline, p.quote), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}

	if err := guanchao.RegisterFor(c, stock.ReportedBatchEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope},
		builtin.Bind(Source, model.MethodOnline, p.batch), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

type quoteProvider struct {
	symbols map[model.InstrumentID]string
	units   realtime.Units
}

func (p quoteProvider) quote(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[stock.ReportedQuote], error) {
	row, at, err := p.single(ctx, id, cursor)
	if err != nil {
		return guanchao.Page[stock.ReportedQuote]{}, err
	}
	return p.decodeQuote(row, id, at)
}

func (p quoteProvider) single(ctx context.Context, id model.InstrumentID, cursor string) (json.RawMessage, model.Instant, error) {
	var empty model.Instant
	sym := p.symbols[id]
	if sym == "" || cursor != "" {
		return nil, empty, model.ErrUnsupported
	}
	rows, received, err := readQuotes(ctx, quotePath+url.QueryEscape(sym))
	if err != nil {
		return nil, empty, err
	}
	if len(rows) == 0 {
		return nil, empty, model.ErrNotCovered
	}
	if len(rows) != 1 {
		return nil, empty, model.ErrProtocol
	}
	return rows[0], received, nil
}

func (p quoteProvider) decodeQuote(raw json.RawMessage, id model.InstrumentID, received model.Instant) (guanchao.Page[stock.ReportedQuote], error) {
	v, err := p.report(raw, id, received)
	if err != nil {
		return guanchao.Page[stock.ReportedQuote]{}, err
	}
	return quotereport.Page(Source, v)
}

func (p quoteProvider) report(raw json.RawMessage, id model.InstrumentID, received model.Instant) (stock.ReportedQuote, error) {
	var empty stock.ReportedQuote
	sym := p.symbols[id]
	var msg realtime.Message
	var err error
	if id.Asset == model.AssetETF {
		msg, err = realtime.DecodeETFQuote(raw, id, p.units.Volume, p.units.Amount)
	} else {
		msg, err = realtime.Decode("quotes", raw, p.units)
	}
	if err != nil {
		return empty, err
	}
	if msg.ID != id || msg.Symbol != sym {
		return empty, model.ErrProtocol
	}
	var state struct {
		Session string `json:"session"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return empty, model.ErrProtocol
	}
	switch state.Session {
	case "", "pre_market", "regular", "after_hours", "closed", "halted", "lunch_break":
	default:
		return empty, model.ErrProtocol
	}
	day, err := model.DateAt(msg.At.Time(), zone)
	if err != nil {
		return empty, err
	}
	q := msg.Quote
	fields := stock.QuoteFields[stock.ReportedValue]{
		Last: (*stock.ReportedValue)(&q.Last), PreviousClose: (*stock.ReportedValue)(&q.PreviousClose),
		Open: (*stock.ReportedValue)(&q.Open), High: (*stock.ReportedValue)(&q.High), Low: (*stock.ReportedValue)(&q.Low),
		Volume: (*stock.ReportedValue)(&q.Volume), Amount: (*stock.ReportedValue)(&q.Amount),
		Change: (*stock.ReportedValue)(q.Change), ChangeRate: (*stock.ReportedValue)(q.ChangeRate), Turnover: (*stock.ReportedValue)(q.Turnover),
	}
	return stock.ReportedQuote{ID: id, Symbol: sym, Echoed: true, Version: QuoteVersion, Date: day, At: &msg.At, Received: received,
		Session: state.Session, Fields: fields, Delivery: stock.DelayUnknown}, nil
}

func newRESTClient(cfg QuoteConfig, marketInterval time.Duration, opts []guanchao.Option) *guanchao.Client {
	market := marketInterval > 0
	maxBytes := int64(1 << 20)
	if market {
		maxBytes = 8 << 20
	}
	return restClient(cfg, marketInterval, maxBytes, func(target string) bool {
		if market {
			return target == marketQuotePath
		}
		return strings.HasPrefix(target, quotePath)
	}, opts)
}

func stockSymbols(ids []model.InstrumentID, grain string) (map[model.InstrumentID]string, []guanchao.Scope, error) {
	if len(ids) == 0 {
		return nil, nil, model.ErrInvalidRequest
	}
	symbols := make(map[model.InstrumentID]string, len(ids))
	var scopes []guanchao.Scope
	seen := map[model.Venue]bool{}
	for _, id := range ids {
		sym, err := realtime.Symbol(id)
		if err != nil {
			return nil, nil, err
		}
		symbols[id] = sym
		if !seen[id.Venue] {
			seen[id.Venue] = true
			scopes = append(scopes, guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: grain})
		}
	}
	return symbols, scopes, nil
}

func restClient(cfg QuoteConfig, interval time.Duration, maxBytes int64, allowed func(string) bool, opts []guanchao.Option) *guanchao.Client {
	token := cfg.Token
	h := guanchao.HTTPConfig{Source: Source, Origin: quoteOrigin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: maxBytes,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: max(6*time.Second, interval)},
		Credentials: func(ctx context.Context, r guanchao.HTTPRequest) (http.Header, error) {
			if r.Method != http.MethodGet || !allowed(r.URL) {
				return nil, model.ErrUnauthorized
			}
			key, err := token.Token(ctx)
			if err != nil {
				return nil, err
			}
			headers := make(http.Header)
			headers.Set("X-API-Key", key)
			return headers, nil
		},
	}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, opts...)...)
	return c
}
