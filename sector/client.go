package sector

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func scope(m model.Market, dates *model.DateRange) guanchao.Scope {
	return guanchao.Scope{Market: m, Asset: model.AssetStock, Granularity: "day", Dates: dates}
}

var membersEndpoint = guanchao.NewEndpoint[Query, View]("sector.members", func(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.Key.Market, &model.DateRange{Start: q.Day, End: q.Day}), nil
})

var historyEndpoint = guanchao.NewEndpoint[HistoryRequest, View]("sector.history", func(q HistoryRequest) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.Key.Market, &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}), nil
})

// MembersEndpoint 返回板块与证券双向查询的端点。
func MembersEndpoint() *guanchao.Endpoint[Query, View] {
	ep := *membersEndpoint
	return &ep
}

// HistoryEndpoint 返回归属历史回放的端点。
func HistoryEndpoint() *guanchao.Endpoint[HistoryRequest, View] {
	ep := *historyEndpoint
	return &ep
}

type provider[Q any] func(context.Context, Q) (model.Result[View], error)

func (p provider[Q]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[View], error) {
	if cursor != "" {
		return guanchao.Page[View]{}, guanchao.ErrCursor
	}
	r, err := p(ctx, q)
	if r.Completeness != "" && r.Completeness != model.NotCovered {
		err = nil
	}
	return guanchao.Page[View]{Result: r}, err
}

func (d *Directory) scopes() []guanchao.Scope {
	var scopes []guanchao.Scope
	seen := map[model.Market]bool{}
	for _, w := range d.windows {
		if !seen[w.key.Market] {
			scopes = append(scopes, scope(w.key.Market, nil))
			seen[w.key.Market] = true
		}
	}
	return scopes
}

// RegisterMembers 注册用户文件的单日归属和板块成员查询。
func (d *Directory) RegisterMembers(c *guanchao.Client) error {
	return d.RegisterMembersFor(c, guanchao.Local)
}

// RegisterMembersFor 单独声明归属及板块成员读取可用的环境。
func (d *Directory) RegisterMembersFor(c *guanchao.Client, env guanchao.Environment) error {
	return guanchao.RegisterFor(c, membersEndpoint, d.source, model.MethodFile, d.scopes(), provider[Query](d.Members), env)
}

// RegisterHistory 注册用户文件的证券归属回放。
func (d *Directory) RegisterHistory(c *guanchao.Client) error {
	return d.RegisterHistoryFor(c, guanchao.Local)
}

// RegisterHistoryFor 单独声明证券归属的历史回放可用的环境。
func (d *Directory) RegisterHistoryFor(c *guanchao.Client, env guanchao.Environment) error {
	return guanchao.RegisterFor(c, historyEndpoint, d.source, model.MethodFile, d.scopes(), provider[HistoryRequest](d.History), env)
}
