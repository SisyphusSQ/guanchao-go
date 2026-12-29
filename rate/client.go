package rate

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func (p Product) capability() string {
	switch p {
	case LPR:
		return "rate.lpr"
	case Shibor:
		return "rate.shibor"
	case FR, FDR:
		return "rate.repo"
	}
	return ""
}

func endpoint(p Product) *guanchao.Endpoint[Query, Fixing] {
	return guanchao.NewEndpoint[Query, Fixing](p.capability(), func(q Query) (guanchao.Scope, error) {
		if !q.valid() || q.Product.capability() != p.capability() {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return guanchao.Scope{Market: model.MarketCN, Granularity: "day", Dates: &q.Dates}, nil
	})
}

var (
	lprEndpoint    = endpoint(LPR)
	shiborEndpoint = endpoint(Shibor)
	repoEndpoint   = endpoint(FR)
)

// LPREndpoint 查询 LPR。
func LPREndpoint() *guanchao.Endpoint[Query, Fixing] { ep := *lprEndpoint; return &ep }

// ShiborEndpoint 查询上海银行间同业拆放利率。
func ShiborEndpoint() *guanchao.Endpoint[Query, Fixing] { ep := *shiborEndpoint; return &ep }

// RepoEndpoint 仅接受明确指定 FR 或 FDR 的请求。
func RepoEndpoint() *guanchao.Endpoint[Query, Fixing] { ep := *repoEndpoint; return &ep }

type provider struct{ book *Book }

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Fixing], error) {
	if cursor != "" {
		return guanchao.Page[Fixing]{}, guanchao.ErrCursor
	}
	r, err := p.book.Lookup(ctx, q)
	if r.Completeness != "" {
		return guanchao.Page[Fixing]{Result: r}, nil
	}
	return guanchao.Page[Fixing]{}, err
}

func (b *Book) register(c *guanchao.Client, p Product, ep *guanchao.Endpoint[Query, Fixing]) error {
	if b != nil {
		for k := range b.series {
			if k.product.capability() == p.capability() {
				return guanchao.Register(c, ep, b.source, model.MethodCustom, []guanchao.Scope{{Market: model.MarketCN, Granularity: "day"}}, provider{b})
			}
		}
	}
	return model.ErrNotCovered
}

// RegisterLPR 注册本库的 LPR 查询。
func (b *Book) RegisterLPR(c *guanchao.Client) error { return b.register(c, LPR, lprEndpoint) }

// RegisterShibor 注册本库的 Shibor 查询。
func (b *Book) RegisterShibor(c *guanchao.Client) error { return b.register(c, Shibor, shiborEndpoint) }

// RegisterRepo 注册本库的回购定盘查询。没有对应产品或期限时不会借用另一序列。
func (b *Book) RegisterRepo(c *guanchao.Client) error { return b.register(c, FR, repoEndpoint) }
