package news

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/filepage"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func scope(k Kind, span *model.TimeRange) guanchao.Scope {
	s := guanchao.Scope{Market: market(k), Granularity: "event", Times: span}
	switch k {
	case Stock:
		s.Asset = model.AssetStock
	case Program:
		s.Granularity = "day"
	}
	return s
}

func endpoint(k Kind) *guanchao.Endpoint[Query, Item] {
	return guanchao.NewEndpoint[Query, Item]("news."+string(k), func(q Query) (guanchao.Scope, error) {
		if q.Feed.Kind != k || !q.valid() {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return scope(k, &q.Times), nil
	})
}

var stockEndpoint = endpoint(Stock)
var flashEndpoint = endpoint(Flash)
var programEndpoint = endpoint(Program)

// StockEndpoint 返回个股新闻端点。
func StockEndpoint() *guanchao.Endpoint[Query, Item] { ep := *stockEndpoint; return &ep }

// FlashEndpoint 返回财经快讯端点。
func FlashEndpoint() *guanchao.Endpoint[Query, Item] { ep := *flashEndpoint; return &ep }

// ProgramEndpoint 返回节目目录端点。
func ProgramEndpoint() *guanchao.Endpoint[Query, Item] { ep := *programEndpoint; return &ep }

type provider struct{ idx *Index }

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Item], error) {
	r, err := p.idx.Lookup(ctx, q)
	if err != nil && r.Completeness == "" {
		return guanchao.Page[Item]{}, err
	}
	binding := []any{p.idx.source, p.idx.snapshot, q}
	return filepage.Slice(r, p.idx.snapshot, binding, func(i Item) any {
		return []any{i.Key(), i.Securities}
	}, q.PageSize, cursor)
}

func (idx *Index) register(c *guanchao.Client, k Kind, ep *guanchao.Endpoint[Query, Item], env guanchao.Environment) error {
	if idx == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, ep, idx.source, model.MethodFile, []guanchao.Scope{scope(k, nil)}, provider{idx}, env)
}

// RegisterStock 注册自备的个股新闻索引。
func (idx *Index) RegisterStock(c *guanchao.Client) error {
	return idx.RegisterStockFor(c, guanchao.Local)
}

// RegisterStockFor 仅登记自备个股新闻资料获准的使用环境。
func (idx *Index) RegisterStockFor(c *guanchao.Client, env guanchao.Environment) error {
	return idx.register(c, Stock, stockEndpoint, env)
}

// RegisterFlash 注册自备的快讯索引。
func (idx *Index) RegisterFlash(c *guanchao.Client) error {
	return idx.RegisterFlashFor(c, guanchao.Local)
}

// RegisterFlashFor 仅登记自备快讯资料获准的使用环境。
func (idx *Index) RegisterFlashFor(c *guanchao.Client, env guanchao.Environment) error {
	return idx.register(c, Flash, flashEndpoint, env)
}

// RegisterProgram 注册自备的节目目录。
func (idx *Index) RegisterProgram(c *guanchao.Client) error {
	return idx.register(c, Program, programEndpoint, guanchao.Local)
}
