package tickflow

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

// ETFQuoteConfig 仅用于本人已获权的沪深 ETF 报价。ConfirmedCNY 逐一列出已核实
// 人民币 ETF 交易工具。量按账户可填份或手，额可填元、千元、万元。未知留空。
type ETFQuoteConfig QuoteConfig

// String 隐藏令牌、传输和证券。
func (ETFQuoteConfig) String() string { return "tickflow.ETFQuoteConfig" }

// GoString 隐藏调试配置。
func (c ETFQuoteConfig) GoString() string { return c.String() }

// NewETFQuoteClient 只注册 ETF 单券 REST 报价。没有股票、整池或批量产品。
// 本人所有进程共用账户限额，单客户端至少间隔六秒。可额外用 WithHTTPQuota 收紧。
func NewETFQuoteClient(cfg ETFQuoteConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.ConfirmedCNY) == 0 || cfg.VolumeUnit != "" && cfg.VolumeUnit != model.UnitLot && cfg.VolumeUnit != model.UnitFundShare || (realtime.Units{Amount: cfg.AmountUnit}).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	p := quoteProvider{symbols: map[model.InstrumentID]string{}, units: realtime.Units{Volume: cfg.VolumeUnit, Amount: cfg.AmountUnit}}
	var scopes []guanchao.Scope
	seen := map[model.Venue]bool{}
	for _, id := range cfg.ConfirmedCNY {
		if err := (etf.QuoteRequest{ID: id, Currency: model.CurrencyCNY}).Validate(); err != nil {
			return nil, err
		}
		suffix := ".SH"
		if id.Venue == model.VenueXSHE {
			suffix = ".SZ"
		}
		p.symbols[id] = id.Code + suffix
		if !seen[id.Venue] {
			seen[id.Venue] = true
			scopes = append(scopes, guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"})
		}
	}
	c := newRESTClient(QuoteConfig(cfg), 0, opts)
	err := guanchao.RegisterFor(c, etf.ReportedQuoteEndpoint(), Source, model.MethodOnline, scopes,
		builtin.Bind(Source, model.MethodOnline, p.etfQuote), guanchao.Local|guanchao.Server|guanchao.Scheduled)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (p quoteProvider) etfQuote(ctx context.Context, q etf.QuoteRequest, cursor string) (guanchao.Page[etf.ReportedQuote], error) {
	var empty guanchao.Page[etf.ReportedQuote]
	row, at, err := p.single(ctx, q.ID, cursor)
	if err != nil {
		return empty, err
	}
	v, err := p.report(row, q.ID, at)
	if err != nil {
		return empty, err
	}
	return quotereport.ETFPage(Source, v)
}
