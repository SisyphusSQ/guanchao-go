package fx

import (
	"context"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (k Kind) capability() string {
	if k == CNYFixing {
		return "fx.fixing"
	}
	return "fx.quote"
}

func endpoint(kind Kind) *guanchao.Endpoint[Query, Observation] {
	return guanchao.NewEndpoint[Query, Observation](kind.capability(), func(q Query) (guanchao.Scope, error) {
		if err := q.validate(); err != nil {
			return guanchao.Scope{}, err
		}
		if q.Key.Kind.capability() != kind.capability() {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		day := q.Key.Date
		return guanchao.Scope{Market: q.Key.Market, Granularity: "day", Dates: &model.DateRange{Start: day, End: day}}, nil
	})
}

var (
	fixingEndpoint = endpoint(CNYFixing)
	quoteEndpoint  = endpoint(Spot)
)

// FixingEndpoint 仅查询人民币中间价。
func FixingEndpoint() *guanchao.Endpoint[Query, Observation] { ep := *fixingEndpoint; return &ep }

// QuoteEndpoint 查询指定类型的外汇买卖报价。
func QuoteEndpoint() *guanchao.Endpoint[Query, Observation] { ep := *quoteEndpoint; return &ep }

type provider struct{ book *Book }

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Observation], error) {
	if cursor != "" {
		return guanchao.Page[Observation]{}, guanchao.ErrCursor
	}
	r, err := p.book.Lookup(ctx, q)
	if r.Completeness != "" {
		return guanchao.Page[Observation]{Result: r}, nil
	}
	return guanchao.Page[Observation]{}, err
}

func (b *Book) register(c *guanchao.Client, env guanchao.Environment, kind Kind, ep *guanchao.Endpoint[Query, Observation]) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	var markets []model.Market
	for k := range b.rows {
		if k.Kind.capability() == kind.capability() && !slices.Contains(markets, k.Market) {
			markets = append(markets, k.Market)
		}
	}
	if len(markets) == 0 {
		return model.ErrNotCovered
	}
	slices.Sort(markets)
	scopes := make([]guanchao.Scope, len(markets))
	for i, m := range markets {
		scopes[i] = guanchao.Scope{Market: m, Granularity: "day"}
	}
	return guanchao.RegisterFor(c, ep, b.source, model.MethodFile, scopes, provider{b}, env)
}

// RegisterFixings 仅为本机注册自备人民币中间价。
func (b *Book) RegisterFixings(c *guanchao.Client) error {
	return b.RegisterFixingsFor(c, guanchao.Local)
}

// RegisterFixingsFor 按已获准用途注册本库有人民币中间价的市场。
func (b *Book) RegisterFixingsFor(c *guanchao.Client, env guanchao.Environment) error {
	return b.register(c, env, CNYFixing, fixingEndpoint)
}

// RegisterQuotes 仅为本机注册自备买卖报价。
func (b *Book) RegisterQuotes(c *guanchao.Client) error {
	return b.RegisterQuotesFor(c, guanchao.Local)
}

// RegisterQuotesFor 按已获准用途注册本库有买卖报价的市场。
func (b *Book) RegisterQuotesFor(c *guanchao.Client, env guanchao.Environment) error {
	return b.register(c, env, Spot, quoteEndpoint)
}
