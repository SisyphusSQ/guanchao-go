package research

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/filepage"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Capability 列出自备目录及其可在本地执行的 Query 字段。并不保证每篇报告都披露了这些字段。
type Capability struct {
	Catalog Catalog
	Local   []string
}

// Capabilities 返回文件中出现的各目录。
func (idx *Index) Capabilities() []Capability {
	var out []Capability
	seen := map[Catalog]bool{}
	for _, a := range idx.archives {
		if seen[a.Catalog] {
			continue
		}
		seen[a.Catalog] = true
		target := "Security"
		if a.Catalog.Kind == Industry {
			target = "Industry"
		}
		out = append(out, Capability{Catalog: a.Catalog, Local: []string{"Dates", "AsOf", "ID", "Type", "Institution", "Analyst", target}})
	}
	return out
}

func scope(c Catalog, dates *model.DateRange) guanchao.Scope {
	s := guanchao.Scope{Market: c.Market, Granularity: "report", Dates: dates}
	if c.Kind == Stock {
		s.Asset = model.AssetStock
	}
	return s
}

func describe(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.Catalog, &q.Dates), nil
}

var searchEndpoint = guanchao.NewEndpoint[Query, Item]("research.search", describe)

// SearchEndpoint 返回普通元数据查询端点。
func SearchEndpoint() *guanchao.Endpoint[Query, Item] {
	ep := *searchEndpoint
	return &ep
}

type provider struct{ idx *Index }

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Item], error) {
	r, err := p.idx.Search(ctx, q)
	if err != nil && r.Completeness == "" {
		return guanchao.Page[Item]{}, err
	}
	binding := []any{p.idx.source, p.idx.snapshot, q}
	return filepage.Slice(r, p.idx.snapshot, binding, func(i Item) any { return []any{i.Key(), i.Securities} }, q.PageSize, cursor)
}

// RegisterSearch 仅注册本地文件能力。查询不调用外部服务。
func (idx *Index) RegisterSearch(c *guanchao.Client) error {
	return idx.RegisterSearchFor(c, guanchao.Local)
}

// RegisterSearchFor 按已确认的使用环境注册自备研报目录，不授予原文或预测权限。
func (idx *Index) RegisterSearchFor(c *guanchao.Client, env guanchao.Environment) error {
	seen := map[guanchao.Scope]bool{}
	var scopes []guanchao.Scope
	for _, a := range idx.archives {
		s := scope(a.Catalog, nil)
		if !seen[s] {
			scopes = append(scopes, s)
			seen[s] = true
		}
	}
	return guanchao.RegisterFor(c, searchEndpoint, idx.source, model.MethodFile, scopes, provider{idx}, env)
}
