package rate

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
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

func (b *Book) register(c *guanchao.Client, env guanchao.Environment, p Product, ep *guanchao.Endpoint[Query, Fixing]) error {
	if b != nil {
		for k := range b.series {
			if k.product.capability() == p.capability() {
				return guanchao.RegisterFor(c, ep, b.source, model.MethodCustom, []guanchao.Scope{{Market: model.MarketCN, Granularity: "day"}}, provider{b}, env)
			}
		}
	}
	return model.ErrNotCovered
}

// RegisterLPR 仅为本机注册 LPR 查询。
func (b *Book) RegisterLPR(c *guanchao.Client) error {
	return b.RegisterLPRFor(c, guanchao.Local)
}

// RegisterLPRFor 为自备 LPR 资料单独声明已获准的使用环境。
func (b *Book) RegisterLPRFor(c *guanchao.Client, env guanchao.Environment) error {
	return b.register(c, env, LPR, lprEndpoint)
}

// RegisterShibor 仅为本机注册 Shibor 查询。
func (b *Book) RegisterShibor(c *guanchao.Client) error {
	return b.RegisterShiborFor(c, guanchao.Local)
}

// RegisterShiborFor 为自备 Shibor 资料单独声明已获准的使用环境。
func (b *Book) RegisterShiborFor(c *guanchao.Client, env guanchao.Environment) error {
	return b.register(c, env, Shibor, shiborEndpoint)
}

// RegisterRepo 仅为本机注册回购定盘查询。
func (b *Book) RegisterRepo(c *guanchao.Client) error {
	return b.RegisterRepoFor(c, guanchao.Local)
}

// RegisterRepoFor 为自备回购定盘资料单独声明已获准的使用环境。
// FR 和 FDR 共用此端点，权限不同时应分别建库。
func (b *Book) RegisterRepoFor(c *guanchao.Client, env guanchao.Environment) error {
	return b.register(c, env, FR, repoEndpoint)
}
