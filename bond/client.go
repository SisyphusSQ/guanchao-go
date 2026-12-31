package bond

import (
	"context"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func termsScope(market model.Market, venue model.Venue, dates *model.DateRange) guanchao.Scope {
	return guanchao.Scope{Market: market, Venue: venue, Asset: model.AssetBond, Granularity: "day", Dates: dates}
}

var termsEndpoint = guanchao.NewEndpoint[Query, Snapshot]("bond.terms", func(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return termsScope(q.Market, q.Venue, &model.DateRange{Start: q.Date, End: q.Date}), nil
})

// TermsEndpoint 返回按业务日查询债券条款和付息日历的端点。
func TermsEndpoint() *guanchao.Endpoint[Query, Snapshot] { e := *termsEndpoint; return &e }

type provider[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (p provider[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, guanchao.ErrCursor
	}
	r, err := p(ctx, q)
	if r.Completeness == "" {
		return guanchao.Page[T]{}, err
	}
	return guanchao.Page[T]{Result: r}, nil
}

// Register 只为实际存有资料的市场及其场所注册自备查询。
func (b *Book) Register(c *guanchao.Client) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	for _, k := range b.keys {
		for _, venue := range []model.Venue{"", k.ID.Venue} {
			s := termsScope(k.ID.Market, venue, nil)
			if !slices.Contains(scopes, s) {
				scopes = append(scopes, s)
			}
		}
	}
	return guanchao.Register(c, termsEndpoint, b.source, model.MethodCustom, scopes, provider[Query, Snapshot](b.Lookup))
}

func conversionScope(q ConversionQuery) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return termsScope(q.ID.Market, q.ID.Venue, &model.DateRange{Start: q.Date, End: q.Date}), nil
}

var conversionEndpoint = guanchao.NewEndpoint[ConversionQuery, Conversion]("convertible.terms", conversionScope)

// ConversionEndpoint 返回单只转债的历史资料与公告日历端点。
func ConversionEndpoint() *guanchao.Endpoint[ConversionQuery, Conversion] {
	e := *conversionEndpoint
	return &e
}

// Register 以关联债券资料的来源名称注册自备转债查询。
func (c *Convertibles) Register(client *guanchao.Client) error {
	if c == nil {
		return model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	for k := range c.contracts {
		s := termsScope(k.ID.Market, k.ID.Venue, nil)
		if !slices.Contains(scopes, s) {
			scopes = append(scopes, s)
		}
	}
	return guanchao.Register(client, conversionEndpoint, c.book.source, model.MethodCustom, scopes, provider[ConversionQuery, Conversion](c.Lookup))
}

var quoteEndpoint = guanchao.NewEndpoint[ConversionQuery, ConvertibleQuote]("convertible.quote", conversionScope)
var premiumEndpoint = guanchao.NewEndpoint[ConversionQuery, Premium]("convertible.premium", conversionScope)

// ConvertibleQuoteEndpoint 查询自有转债当日收盘记录。
func ConvertibleQuoteEndpoint() *guanchao.Endpoint[ConversionQuery, ConvertibleQuote] {
	e := *quoteEndpoint
	return &e
}

// PremiumEndpoint 复算同日理论转股价值与转股溢价率。
func PremiumEndpoint() *guanchao.Endpoint[ConversionQuery, Premium] { e := *premiumEndpoint; return &e }

func (m *ConvertibleMarket) scopes() []guanchao.Scope {
	var scopes []guanchao.Scope
	for k := range m.bonds {
		s := termsScope(k.Subject.ID.Market, k.Subject.ID.Venue, nil)
		if !slices.Contains(scopes, s) {
			scopes = append(scopes, s)
		}
	}
	return scopes
}

// RegisterQuotes 注册转债原始行情，来源方式为 MethodCustom。
func (m *ConvertibleMarket) RegisterQuotes(client *guanchao.Client) error {
	if m == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.Register(client, quoteEndpoint, m.source, model.MethodCustom, m.scopes(), provider[ConversionQuery, ConvertibleQuote](m.Quote))
}

// RegisterPremium 注册本地转股计算，来源方式为 MethodCompute。
func (m *ConvertibleMarket) RegisterPremium(client *guanchao.Client) error {
	if m == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.Register(client, premiumEndpoint, m.source, model.MethodCompute, m.scopes(), provider[ConversionQuery, Premium](m.Premium))
}
