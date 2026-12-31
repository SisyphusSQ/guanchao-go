package disclosure

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/filepage"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func scope(venue model.Venue, dates *model.DateRange) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "day", Dates: dates}
}

func describe(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.Venue, &q.Dates), nil
}

var noticeEndpoint = guanchao.NewEndpoint[Query, Item]("disclosure.notice", describe)
var hintEndpoint = guanchao.NewEndpoint[Query, Item]("disclosure.hint", describe)

// NoticeEndpoint 返回公告和修订查询端点。
func NoticeEndpoint() *guanchao.Endpoint[Query, Item] {
	ep := *noticeEndpoint
	return &ep
}

// HintEndpoint 返回 F10 提示查询端点。
func HintEndpoint() *guanchao.Endpoint[Query, Item] {
	ep := *hintEndpoint
	return &ep
}

type provider struct {
	idx  *Index
	kind Kind
}

func (p provider) register(c *guanchao.Client, ep *guanchao.Endpoint[Query, Item], env guanchao.Environment) error {
	scopes := []guanchao.Scope{scope("", nil)}
	for _, v := range venues {
		scopes = append(scopes, scope(v, nil))
	}
	return guanchao.RegisterFor(c, ep, p.idx.source, model.MethodFile, scopes, p, env)
}

// RegisterNotices 仅注册本机使用的自备公告索引。
func (idx *Index) RegisterNotices(c *guanchao.Client) error {
	return idx.RegisterNoticesFor(c, guanchao.Local)
}

// RegisterNoticesFor 按已获准的用途注册公告索引，不授予 F10 提示、正文或附件权限。
func (idx *Index) RegisterNoticesFor(c *guanchao.Client, env guanchao.Environment) error {
	return (provider{idx, Notice}).register(c, noticeEndpoint, env)
}

// RegisterHints 仅注册本机使用的自备 F10 提示索引。
func (idx *Index) RegisterHints(c *guanchao.Client) error {
	return idx.RegisterHintsFor(c, guanchao.Local)
}

// RegisterHintsFor 按已获准的用途注册 F10 提示，不授予公告查询权限。
func (idx *Index) RegisterHintsFor(c *guanchao.Client, env guanchao.Environment) error {
	return (provider{idx, Hint}).register(c, hintEndpoint, env)
}

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Item], error) {
	r, err := p.idx.query(ctx, q, p.kind, false)
	if err != nil && r.Completeness == "" {
		return guanchao.Page[Item]{}, err
	}
	binding := []any{p.idx.source, p.idx.snapshot, p.kind, q}
	return filepage.Slice(r, p.idx.snapshot, binding, func(i Item) any {
		return []any{i.Security, i.Sources[0].Instrument}
	}, q.PageSize, cursor)
}
