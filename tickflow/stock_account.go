package tickflow

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// StockAccountConfig 为账户单券产品限定已核实的人民币股票。
// 每个客户端只登记构造函数选中的能力，账户额度和市场权限仍须逐项核实。
type StockAccountConfig struct {
	Token        guanchao.TokenSource          `json:"-"`
	Transport    http.RoundTripper             `json:"-"`
	ConfirmedCNY []model.InstrumentID          `json:"-"`
	Diagnose     func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不展示账户配置及持有权限的标的。
func (StockAccountConfig) String() string { return "tickflow.StockAccountConfig" }

// GoString 隐藏调试配置。
func (c StockAccountConfig) GoString() string { return c.String() }

type singleStock struct {
	symbols map[model.InstrumentID]string
	prefix  string
}

func singleStockClient[Q, T any](cfg StockAccountConfig, grain, prefix string, ep *guanchao.Endpoint[Q, T], read func(singleStock, context.Context, Q, string) (guanchao.Page[T], error), opts []guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	syms, scopes, err := stockSymbols(cfg.ConfirmedCNY, grain)
	if err != nil {
		return nil, err
	}
	targets := make(map[string]bool, len(syms))
	for _, symbol := range syms {
		targets[prefix+symbol] = true
	}
	cc := QuoteConfig{Token: cfg.Token, Transport: cfg.Transport, Diagnose: cfg.Diagnose}
	c := restClient(cc, 0, 1<<20, func(target string) bool { return targets[target] }, opts)
	p := singleStock{symbols: syms, prefix: prefix}
	fetch := func(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
		return read(p, ctx, q, cursor)
	}
	if err := guanchao.RegisterFor(c, ep, Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func (p singleStock) read(ctx context.Context, id model.InstrumentID, cursor string) (json.RawMessage, model.Instant, error) {
	var received model.Instant
	if cursor != "" {
		return nil, received, guanchao.ErrCursor
	}
	symbol := p.symbols[id]
	if symbol == "" {
		return nil, received, model.ErrUnsupported
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: p.prefix + symbol, RequireAuth: true})
	if err != nil {
		return nil, received, err
	}
	received, err = quotereport.Received(resp)
	if err != nil {
		return nil, received, err
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if strictjson.Decode(resp.Body, &envelope) != nil || len(envelope.Data) == 0 {
		return nil, received, model.ErrProtocol
	}
	return envelope.Data, received, nil
}
