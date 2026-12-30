package tickflow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/tickflow/realtime"
)

const (
	// QuoteVersion 标识 REST 报价协议，与推送和历史行情分开。
	QuoteVersion = "tickflow-v1.quotes"
	quoteOrigin  = "https://api.tickflow.org"
	quotePath    = quoteOrigin + "/v1/quotes?symbols="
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
	p := quoteProvider{symbols: map[model.InstrumentID]string{}, units: realtime.Units{Volume: cfg.VolumeUnit, Amount: cfg.AmountUnit}}
	if cfg.Transport == nil || len(cfg.ConfirmedCNY) == 0 || p.units.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	seen := map[model.Venue]bool{}
	for _, id := range cfg.ConfirmedCNY {
		sym, err := realtime.Symbol(id)
		if err != nil {
			return nil, err
		}
		p.symbols[id] = sym
		if !seen[id.Venue] {
			seen[id.Venue] = true
			scopes = append(scopes, guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"})
		}
	}
	token := cfg.Token
	h := guanchao.HTTPConfig{Source: Source, Origin: quoteOrigin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 1 << 20,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: 6 * time.Second},
		Credentials: func(ctx context.Context, r guanchao.HTTPRequest) (http.Header, error) {
			if r.Method != http.MethodGet || !strings.HasPrefix(r.URL, quotePath) {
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
	if err := guanchao.RegisterFor(c, stock.ReportedQuoteEndpoint(), Source, model.MethodOnline, scopes,
		builtin.Bind(Source, model.MethodOnline, p.quote), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	scope := guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}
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
	var empty guanchao.Page[stock.ReportedQuote]
	sym := p.symbols[id]
	if sym == "" || cursor != "" {
		return empty, model.ErrUnsupported
	}
	rows, received, err := readQuotes(ctx, quotePath+url.QueryEscape(sym))
	if err != nil {
		return empty, err
	}
	if len(rows) == 0 {
		return empty, model.ErrNotCovered
	}
	if len(rows) != 1 {
		return empty, model.ErrProtocol
	}
	return p.decodeQuote(rows[0], id, received)
}

func (p quoteProvider) decodeQuote(raw json.RawMessage, id model.InstrumentID, received model.Instant) (guanchao.Page[stock.ReportedQuote], error) {
	var empty guanchao.Page[stock.ReportedQuote]
	sym := p.symbols[id]
	msg, err := realtime.Decode("quotes", raw, p.units)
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
	return quotereport.Page(Source, stock.ReportedQuote{ID: id, Symbol: sym, Echoed: true, Version: QuoteVersion, Date: day, At: &msg.At, Received: received,
		Session: state.Session, Fields: fields, Delivery: stock.DelayUnknown})
}
