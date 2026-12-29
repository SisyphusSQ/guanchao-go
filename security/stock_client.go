package security

import (
	"context"
	"errors"
	"strings"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func stockFailure(object string, coverage model.Coverage, err error) model.Failure {
	kind := model.ErrData
	if errors.Is(err, model.ErrNotCovered) || errors.Is(err, model.ErrTimeUncertain) {
		kind = model.ErrNotCovered
	}
	return model.Failure{Object: object, Coverage: coverage, Err: model.NewError(kind, err)}
}

func stockScopes(expected []Scope, grains ...string) []guanchao.Scope {
	var scopes []guanchao.Scope
	markets := make(map[model.Market]bool)
	for _, s := range expected {
		if s.Asset != model.AssetStock {
			continue
		}
		for _, grain := range grains {
			scope := guanchao.Scope{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Granularity: grain}
			scopes = append(scopes, scope)
			if !markets[s.Market] {
				scope.Venue = ""
				scopes = append(scopes, scope)
			}
		}
		markets[s.Market] = true
	}
	return scopes
}

func stockScope(m model.Market, v model.Venue, dates model.DateRange) (guanchao.Scope, error) {
	if (model.Coverage{Market: m, Dates: &dates}).Validate() != nil || v != "" && model.ValidateMarketVenue(m, v) != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: m, Venue: v, Asset: model.AssetStock, Granularity: "day", Dates: &dates}, nil
}

func (q UniverseQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for _, board := range q.Boards {
		if strings.TrimSpace(board) == "" {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	s, err := stockScope(q.Market, q.Venue, model.DateRange{Start: q.Day, End: q.Day})
	if !q.At.IsZero() {
		s.Granularity = "instant"
	}
	return s, err
}

var universeEndpoint = guanchao.NewEndpoint[UniverseQuery, Member]("security.universe", UniverseQuery.describe)

// UniverseEndpoint 返回股票池端点。
func UniverseEndpoint() *guanchao.Endpoint[UniverseQuery, Member] {
	ep := *universeEndpoint
	return &ep
}

// Register 将股票池注册为本地计算能力。
func (u *Universe) Register(c *guanchao.Client) error {
	return guanchao.Register(c, universeEndpoint, u.source, model.MethodCompute, stockScopes(u.directory.scopes, "day", "instant"), stockProvider[UniverseQuery, Member](u.lookup))
}

func (q IPOQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.ID != "" && strings.TrimSpace(string(q.ID)) == "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return stockScope(q.Market, q.Venue, q.Dates)
}

var ipoEndpoint = guanchao.NewEndpoint[IPOQuery, IPORecord]("security.ipo", IPOQuery.describe)

// IPOEndpoint 返回新股发行日历端点。
func IPOEndpoint() *guanchao.Endpoint[IPOQuery, IPORecord] {
	ep := *ipoEndpoint
	return &ep
}

// Register 注册用户自备的新股发行资料。
func (c *IPOCalendar) Register(client *guanchao.Client) error {
	return guanchao.Register(client, ipoEndpoint, c.source, model.MethodCustom, stockScopes(c.scopes, "day"), stockProvider[IPOQuery, IPORecord](c.lookup))
}

type stockProvider[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (p stockProvider[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, model.ErrInvalidRequest
	}
	r, err := p(ctx, q)
	return guanchao.Page[T]{Result: r}, err
}
