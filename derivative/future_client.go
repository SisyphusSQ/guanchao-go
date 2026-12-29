package derivative

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func futureScope(venue model.Venue) guanchao.Scope {
	return marketKey{model.MarketCN, venue, model.AssetFuture}.scope("day")
}

func (d FutureDay) describe(asOf time.Time) (guanchao.Scope, error) {
	if asOf.IsZero() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if err := d.validate(); err != nil {
		return guanchao.Scope{}, err
	}
	scope := futureScope(d.Venue)
	scope.Dates = &model.DateRange{Start: d.Date, End: d.Date}
	return scope, nil
}

func (q DailyQuery) describe() (guanchao.Scope, error) {
	if q.Month != "" && !validMonth(q.Month) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return q.FutureDay.describe(q.AsOf)
}

func (q MembersQuery) describe() (guanchao.Scope, error) {
	if err := q.Scope.validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return q.FutureDay.describe(q.AsOf)
}

var (
	futureDailyEndpoint   = guanchao.NewEndpoint[DailyQuery, FutureDaily]("future.daily", DailyQuery.describe)
	futureMembersEndpoint = guanchao.NewEndpoint[MembersQuery, MemberRanking]("future.members", MembersQuery.describe)
)

// FutureDailyEndpoint 返回具体合约日行情及结算端点。
func FutureDailyEndpoint() *guanchao.Endpoint[DailyQuery, FutureDaily] {
	ep := *futureDailyEndpoint
	return &ep
}

// FutureMembersEndpoint 返回会员成交、持买及持卖端点。
func FutureMembersEndpoint() *guanchao.Endpoint[MembersQuery, MemberRanking] {
	ep := *futureMembersEndpoint
	return &ep
}

type futureReader[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (read futureReader[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, guanchao.ErrCursor
	}
	r, err := read(ctx, q)
	if r.Completeness != "" {
		err = nil
	}
	return guanchao.Page[T]{Result: r}, err
}

func (b *Futures) scopes(rankings bool) []guanchao.Scope {
	var scopes []guanchao.Scope
	seen := make(map[model.Venue]bool)
	for key := range b.files {
		if supportedFuture(key.Venue) && !seen[key.Venue] && (key.ranking.Level != "") == rankings {
			scopes = append(scopes, futureScope(key.Venue))
			seen[key.Venue] = true
		}
	}
	return scopes
}

// RegisterDaily 注册已提供日表的场所，具体范围以查询返回的覆盖为准。
func (b *Futures) RegisterDaily(client *guanchao.Client) error {
	return guanchao.Register(client, FutureDailyEndpoint(), b.source, model.MethodFile, b.scopes(false), futureReader[DailyQuery, FutureDaily](b.Daily))
}

// RegisterMembers 注册已提供会员排名文件的场所，不启用交易所直连。
func (b *Futures) RegisterMembers(client *guanchao.Client) error {
	return guanchao.Register(client, FutureMembersEndpoint(), b.source, model.MethodFile, b.scopes(true), futureReader[MembersQuery, MemberRanking](b.Members))
}
