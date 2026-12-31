package etf

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func scope(venue model.Venue, kind Kind, dates *model.DateRange) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Granularity: string(kind), Dates: dates}
}

var quoteEndpoint = guanchao.NewEndpoint[QuoteQuery, Quote]("etf.quote", func(q QuoteQuery) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.Instrument.Venue, q.Kind, &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}), nil
})
var sharesEndpoint = guanchao.NewEndpoint[Query, Shares]("etf.shares", func(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.Instrument.Venue, Daily, &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}), nil
})
var premiumEndpoint = guanchao.NewEndpoint[PremiumQuery, Premium]("etf.premium", func(q PremiumQuery) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	kind := Daily
	if q.Basis == PriceToIOPV {
		kind = Snapshot
	}
	return scope(q.Instrument.Venue, kind, &model.DateRange{Start: min(q.PriceDay, q.ReferenceDay), End: max(q.PriceDay, q.ReferenceDay)}), nil
})

// QuoteEndpoint 返回行情查询端点。
func QuoteEndpoint() *guanchao.Endpoint[QuoteQuery, Quote] { ep := *quoteEndpoint; return &ep }

// SharesEndpoint 返回披露份额端点。
func SharesEndpoint() *guanchao.Endpoint[Query, Shares] { ep := *sharesEndpoint; return &ep }

// PremiumEndpoint 返回折溢价计算端点。
func PremiumEndpoint() *guanchao.Endpoint[PremiumQuery, Premium] { ep := *premiumEndpoint; return &ep }

type provider[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (p provider[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, guanchao.ErrCursor
	}
	r, err := p(ctx, q)
	if r.Completeness != "" && r.Completeness != model.NotCovered {
		err = nil
	}
	return guanchao.Page[T]{Result: r}, err
}

func (s series[T]) scopes(kind Kind) []guanchao.Scope {
	var out []guanchao.Scope
	seen := map[model.Venue]bool{}
	for l := range s {
		if venue := l.Instrument.Venue; !seen[venue] {
			out = append(out, scope(venue, kind, nil))
			seen[venue] = true
		}
	}
	return out
}
func (b *Book) priceScopes() []guanchao.Scope {
	return append(b.prices[Daily].scopes(Daily), b.prices[Snapshot].scopes(Snapshot)...)
}

// RegisterQuote 仅为本机注册自备日线及盘中行情。
func (b *Book) RegisterQuote(c *guanchao.Client) error {
	return b.RegisterQuoteFor(c, guanchao.Local)
}

// RegisterQuoteFor 按已获准用途注册资料中实际存在的场所和行情粒度。
func (b *Book) RegisterQuoteFor(c *guanchao.Client, env guanchao.Environment) error {
	s := b.priceScopes()
	if len(s) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.RegisterFor(c, quoteEndpoint, b.source, model.MethodCustom, s, provider[QuoteQuery, Quote](b.Quote), env)
}

// RegisterShares 仅为本机注册自备份额披露。
func (b *Book) RegisterShares(c *guanchao.Client) error {
	return b.RegisterSharesFor(c, guanchao.Local)
}

// RegisterSharesFor 按已获准用途注册已披露份额，不注册行情。
func (b *Book) RegisterSharesFor(c *guanchao.Client, env guanchao.Environment) error {
	s := b.shares.scopes(Daily)
	if len(s) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.RegisterFor(c, sharesEndpoint, b.source, model.MethodCustom, s, provider[Query, Shares](b.Shares), env)
}

// RegisterPremium 仅为本机注册折溢价计算。
func (b *Book) RegisterPremium(c *guanchao.Client) error {
	return b.RegisterPremiumFor(c, guanchao.Local)
}

// RegisterPremiumFor 按已获准用途注册折溢价计算，不注册各输入端点。
// 结果会返回已知的原始两侧，调用方须确认输入资料可用于该环境及输出。
func (b *Book) RegisterPremiumFor(c *guanchao.Client, env guanchao.Environment) error {
	s := b.priceScopes()
	if len(s) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.RegisterFor(c, premiumEndpoint, b.source, model.MethodCompute, s, provider[PremiumQuery, Premium](b.Premium), env)
}
