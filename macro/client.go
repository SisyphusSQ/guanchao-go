package macro

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func describe(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: q.Market, Granularity: string(q.Frequency), Dates: &q.Ends}, nil
}

func (k Key) pmi() bool { return k.Indicator == ManufacturingPMI || k.Indicator == NonManufacturingPMI }

var seriesEndpoint = guanchao.NewEndpoint[Query, Observation]("macro.series", describe)
var pmiEndpoint = guanchao.NewEndpoint[Query, Observation]("macro.pmi", func(q Query) (guanchao.Scope, error) {
	if !q.Key.pmi() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return describe(q)
})

// SeriesEndpoint 用于自有序列库。
func SeriesEndpoint() *guanchao.Endpoint[Query, Observation] { ep := *seriesEndpoint; return &ep }

// PMIEndpoint 用于经核准的本地采购经理指数文件。
func PMIEndpoint() *guanchao.Endpoint[Query, Observation] { ep := *pmiEndpoint; return &ep }

type provider struct{ c *Catalog }

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Observation], error) {
	if cursor != "" {
		return guanchao.Page[Observation]{}, guanchao.ErrCursor
	}
	r, err := p.c.lookup(ctx, q)
	return guanchao.Page[Observation]{Result: r}, err
}

// Register 按已载入的市场和频率注册本机路径。统计局路径仅声明宏观 PMI 文件。
func (c *Catalog) Register(client *guanchao.Client) error {
	return c.RegisterFor(client, guanchao.Local)
}

// RegisterFor 仅为自备序列声明已获准的用途。内置统计局手工文件保持仅限本机。
func (c *Catalog) RegisterFor(client *guanchao.Client, env guanchao.Environment) error {
	if c == nil {
		return model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	seen := map[guanchao.Scope]bool{}
	for _, k := range c.keys {
		s := guanchao.Scope{Market: k.Market, Granularity: string(k.Frequency)}
		if !seen[s] {
			seen[s] = true
			scopes = append(scopes, s)
		}
	}
	p := provider{c}
	if c.source == PMISource {
		if env != guanchao.Local {
			return model.ErrUnsupported
		}
		return guanchao.Register(client, PMIEndpoint(), c.source, c.method, scopes, builtin.Bind(c.source, c.method, p.FetchPage))
	}
	return guanchao.RegisterFor(client, SeriesEndpoint(), c.source, c.method, scopes, p, env)
}
