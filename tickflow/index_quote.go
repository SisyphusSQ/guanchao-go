package tickflow

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// IndexQuoteConfig 仅限本人已获权的指数 REST 账户。Confirmed 逐个声明核实
// 的场所标识及发布方。与股票、ETF、推送及匿名指数名录权限隔离。
type IndexQuoteConfig struct {
	Token     guanchao.TokenSource          `json:"-"`
	Transport http.RoundTripper             `json:"-"`
	Confirmed []index.QuoteRequest          `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 保护账户与标的。
func (IndexQuoteConfig) String() string { return "tickflow.IndexQuoteConfig" }

// GoString 避免调试输出展开配置。
func (c IndexQuoteConfig) GoString() string { return c.String() }

// NewIndexQuoteClient 注册单指数 REST 报价，逐次校验标识，使用者另核全账户额度。
// 不读取股票扩展字段，不把成交量、成交额视为成份股合计。
func NewIndexQuoteClient(cfg IndexQuoteConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Confirmed) == 0 {
		return nil, model.ErrInvalidRequest
	}
	p := quoteProvider{symbols: map[model.InstrumentID]string{}}
	publishers := map[model.InstrumentID]string{}
	allowed := map[string]bool{}
	var scopes []guanchao.Scope
	seen := map[model.Venue]bool{}
	for _, q := range cfg.Confirmed {
		if err := q.Validate(); err != nil {
			return nil, err
		}
		id := q.ID
		if prior := publishers[id]; prior != "" && prior != q.Publisher {
			return nil, model.ErrInvalidRequest
		}
		publishers[id] = q.Publisher
		suffix := ".SH"
		if id.Venue == model.VenueXSHE {
			suffix = ".SZ"
		}
		p.symbols[id] = id.Code + suffix
		allowed[quotePath+p.symbols[id]] = true
		if !seen[id.Venue] {
			scopes = append(scopes, guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"})
			seen[id.Venue] = true
		}
	}
	c := restClient(QuoteConfig{Token: cfg.Token, Transport: cfg.Transport, Diagnose: cfg.Diagnose}, 0, 1<<20, func(target string) bool { return allowed[target] }, opts)
	fetch := func(ctx context.Context, q index.QuoteRequest, cursor string) (guanchao.Page[index.ReportedQuote], error) {
		var empty guanchao.Page[index.ReportedQuote]
		if publishers[q.ID] != q.Publisher {
			return empty, model.ErrUnsupported
		}
		raw, received, err := p.single(ctx, q.ID, cursor)
		if err != nil {
			return empty, err
		}
		return indexQuote(q, p.symbols[q.ID], raw, received)
	}
	if err := guanchao.RegisterFor(c, index.ReportedQuoteEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func indexQuote(q index.QuoteRequest, symbol string, raw json.RawMessage, received model.Instant) (guanchao.Page[index.ReportedQuote], error) {
	var page guanchao.Page[index.ReportedQuote]
	var fields map[string]json.RawMessage
	var code, region, session string
	var ms int64
	if strictjson.Decode(raw, &fields) != nil || json.Unmarshal(fields["symbol"], &code) != nil || code != symbol ||
		json.Unmarshal(fields["region"], &region) != nil || region != "CN" ||
		json.Unmarshal(fields["timestamp"], &ms) != nil || ms <= 0 ||
		fields["session"] != nil && json.Unmarshal(fields["session"], &session) != nil {
		return page, model.ErrProtocol
	}
	switch session {
	case "", "pre_market", "regular", "after_hours", "closed", "halted", "lunch_break":
	default:
		return page, model.ErrProtocol
	}
	at, err := model.ParseInstant(time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z"))
	if err != nil || at.Time().After(received.Time()) {
		return page, model.NewError(model.ErrData, model.ErrInvalidTime)
	}
	date, err := model.DateAt(at.Time(), zone)
	if err != nil {
		return page, err
	}
	v := index.ReportedQuote{Observation: index.Observation{QuoteRequest: q, Symbol: symbol, Zone: zone, Version: QuoteVersion, Echoed: true, At: &at, Date: date, Received: received}, Session: session}
	out := &page.Result
	cov := model.Coverage{Market: q.ID.Market, Dates: &model.DateRange{Start: date, End: date}}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Collected: &received, Precision: model.PrecisionMillisecond, Coverage: cov}
	gap := func(field string, kind model.ErrorKind, err error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: field, Coverage: cov, Err: model.NewError(kind, err)})
	}
	gap("turnover", model.ErrNotCovered, index.ErrUnverifiedTurnover)
	for _, f := range []struct {
		name string
		dst  **model.Decimal
	}{
		{"last_price", &v.Last}, {"prev_close", &v.PreviousClose}, {"open", &v.Open}, {"high", &v.High}, {"low", &v.Low}, {"volume", &v.RawVolume}, {"amount", &v.RawAmount},
	} {
		b := fields[f.name]
		var count int64
		switch {
		case string(b) == "null":
			gap(f.name, model.ErrNotCovered, nil)
			continue
		case len(b) == 0 || b[0] != '-' && (b[0] < '0' || b[0] > '9') || f.name == "volume" && json.Unmarshal(b, &count) != nil:
			gap(f.name, model.ErrProtocol, nil)
			continue
		}
		n, e := (table.Cell{Raw: string(b)}).Decimal()
		if e != nil || n.Sign() < 0 {
			gap(f.name, model.ErrData, model.ErrInvalidValue)
			continue
		}
		if n.Sign() == 0 && (f.name == "last_price" || f.name == "prev_close") {
			gap(f.name, model.ErrNotCovered, nil)
		}
		*f.dst = &n
	}
	out.Completeness = model.Partial
	out.Records = []model.Record[index.ReportedQuote]{{Value: v}}
	return page, nil
}
