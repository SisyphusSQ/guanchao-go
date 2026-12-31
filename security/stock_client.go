package security

import (
	"context"
	"errors"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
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
		if !stockPointDay(q.Market, q.Venue, q.Day, q.At) {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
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

// Register 将股票池计算注册为本机使用。
func (u *Universe) Register(c *guanchao.Client) error {
	return u.RegisterFor(c, guanchao.Local)
}

// RegisterFor 注册股票池计算。目录和各场所的状态资料均须允许在指定环境使用。
func (u *Universe) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	return guanchao.RegisterFor(c, universeEndpoint, u.source, model.MethodCompute, stockScopes(u.directory.scopes, "day", "instant"), stockProvider[UniverseQuery, Member](u.lookup), env)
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

// Register 将自备的新股发行资料注册为本机使用。
func (c *IPOCalendar) Register(client *guanchao.Client) error {
	return c.RegisterFor(client, guanchao.Local)
}

// RegisterFor 在已获许可的环境中注册自备的新股发行资料。
func (c *IPOCalendar) RegisterFor(client *guanchao.Client, env guanchao.Environment) error {
	return guanchao.RegisterFor(client, ipoEndpoint, c.source, model.MethodCustom, stockScopes(c.scopes, "day"), stockProvider[IPOQuery, IPORecord](c.lookup), env)
}

type stockProvider[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (p stockProvider[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, model.ErrInvalidRequest
	}
	r, err := p(ctx, q)
	return guanchao.Page[T]{Result: r}, err
}
