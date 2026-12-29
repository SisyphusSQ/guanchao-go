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

type termsProvider struct{ book *Book }

func (p termsProvider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Snapshot], error) {
	if cursor != "" {
		return guanchao.Page[Snapshot]{}, guanchao.ErrCursor
	}
	r, err := p.book.Lookup(ctx, q)
	if r.Completeness == "" {
		return guanchao.Page[Snapshot]{}, err
	}
	return guanchao.Page[Snapshot]{Result: r}, nil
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
	return guanchao.Register(c, termsEndpoint, b.source, model.MethodCustom, scopes, termsProvider{b})
}
