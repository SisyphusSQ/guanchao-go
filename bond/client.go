package bond

import (
	"context"
	"slices"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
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

var conversionEndpoint = guanchao.NewEndpoint[ConversionQuery, Conversion]("convertible.terms", func(q ConversionQuery) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return termsScope(q.ID.Market, q.ID.Venue, &model.DateRange{Start: q.Date, End: q.Date}), nil
})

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
