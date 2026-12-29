package fund

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func navScope(m model.Market, days []model.Date) guanchao.Scope {
	s := guanchao.Scope{Market: m, Asset: model.AssetFund, Granularity: "day"}
	if len(days) > 0 {
		s.Dates = &model.DateRange{Start: days[0], End: days[len(days)-1]}
	}
	return s
}

var navEndpoint = guanchao.NewEndpoint[NAVQuery, NAVRecord]("fund.nav", NAVQuery.describe)
var rankEndpoint = guanchao.NewEndpoint[RankQuery, Ranking]("fund.rank", RankQuery.describe)

// NAVEndpoint 返回按日查询份额净值的端点。
func NAVEndpoint() *guanchao.Endpoint[NAVQuery, NAVRecord] { ep := *navEndpoint; return &ep }

// RankEndpoint 返回按同类份额计算排行的端点。
func RankEndpoint() *guanchao.Endpoint[RankQuery, Ranking] { ep := *rankEndpoint; return &ep }

func (n *NAV) scopes() []guanchao.Scope {
	seen := map[model.Market]bool{}
	var scopes []guanchao.Scope
	for key := range n.data {
		if !seen[key.Market] {
			scopes = append(scopes, navScope(key.Market, nil))
			seen[key.Market] = true
		}
	}
	return scopes
}

type navProvider[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (p navProvider[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, guanchao.ErrCursor
	}
	r, err := p(ctx, q)
	if r.Completeness != "" && r.Completeness != model.NotCovered {
		err = nil
	}
	return guanchao.Page[T]{Result: r}, err
}

// RegisterNAV 注册用户提供的净值和收益记录。
func (n *NAV) RegisterNAV(c *guanchao.Client) error {
	return guanchao.Register(c, navEndpoint, n.source, model.MethodCustom, n.scopes(), navProvider[NAVQuery, NAVRecord](n.Lookup))
}

// RegisterRank 注册本地排行计算。
func (n *NAV) RegisterRank(c *guanchao.Client) error {
	return guanchao.Register(c, rankEndpoint, n.source, model.MethodCompute, n.scopes(), navProvider[RankQuery, Ranking](n.Rank))
}
