package research

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/content"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// NaturalQuery 是一次显式请求。Confirm 只代表用户选择发送此次提示，不代替专用权限。
// 只使用单次 Query，Filters.PageSize 须为零，避免在自动翻页时反复发送提示。
type NaturalQuery struct {
	Filters Query
	Prompt  string
	Confirm bool
}

// String 不打印提示和授权选择。
func (NaturalQuery) String() string { return "research.NaturalQuery" }

// GoString 对调试格式隐藏请求。
func (q NaturalQuery) GoString() string { return q.String() }

// MarshalJSON 禁止将提示或权限写入通用查询续点。
func (NaturalQuery) MarshalJSON() ([]byte, error) { return nil, model.ErrUnsupported }

// Matches 只接收当前目录内的报告版本身份。Complete 不明确时报告部分覆盖。
type Matches struct {
	IDs      []content.ID
	Complete bool
}

// NaturalProvider 由获得专用许可的调用方提供并管理认证。
// Authorize 必须按当前账号和指定目录检查权限，明确返回 true 后才会调用 Match。
// Match 只接收目录与用户本次输入的提示，不接收文件、报告或本地筛选条件。
type NaturalProvider struct {
	Authorize func(context.Context, Catalog) (bool, error)
	Match     func(context.Context, Catalog, string) (Matches, error)
}

var naturalEndpoint = guanchao.NewEndpoint[NaturalQuery, Item]("research.nl", func(q NaturalQuery) (guanchao.Scope, error) {
	if strings.TrimSpace(q.Prompt) == "" || q.Filters.PageSize != 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return describe(q.Filters)
})

// NaturalEndpoint 是独立于 SearchEndpoint 的用户自定义能力。
func NaturalEndpoint() *guanchao.Endpoint[NaturalQuery, Item] {
	ep := *naturalEndpoint
	return &ep
}

type natural struct {
	idx     *Index
	source  string
	catalog Catalog
	service NaturalProvider
}

// RegisterNatural 把单个已获准的目录显式绑定到调用方适配器。每次查询仍需本人确认及权限检查。
// source 为调用方服务的公开标识，不能使用内置渠道标识。不同服务可按各自授权分别注册。
func (idx *Index) RegisterNatural(c *guanchao.Client, source string, catalog Catalog, service NaturalProvider) error {
	if service.Authorize == nil || service.Match == nil {
		return model.ErrInvalidRequest
	}
	if !slices.ContainsFunc(idx.archives, func(a Archive) bool { return a.Catalog == catalog }) {
		return model.ErrUnsupported
	}
	return guanchao.Register(c, naturalEndpoint, source, model.MethodCustom, []guanchao.Scope{scope(catalog, nil)}, natural{idx, source, catalog, service})
}

// 适配器错误可能包含提示、响应或授权材料。仅透传已知分类，不保留原始错误对象。
func serviceError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	}
	for _, kind := range []model.ErrorKind{model.ErrUnauthorized, model.ErrUnsupported, model.ErrQuota, model.ErrRateLimited, model.ErrTimeout, model.ErrCanceled, model.ErrNotCovered, model.ErrInvalidRequest, model.ErrProtocol, model.ErrParse, model.ErrData} {
		if errors.Is(err, kind) {
			return kind
		}
	}
	return model.ErrTransport
}

func (n natural) FetchPage(ctx context.Context, q NaturalQuery, cursor string) (guanchao.Page[Item], error) {
	if cursor != "" {
		return guanchao.Page[Item]{}, guanchao.ErrCursor
	}
	if q.Filters.Catalog != n.catalog {
		return guanchao.Page[Item]{}, model.ErrUnsupported
	}
	if !q.Confirm {
		return guanchao.Page[Item]{}, model.ErrUnauthorized
	}
	allowed, err := n.service.Authorize(ctx, n.catalog)
	if err != nil {
		return guanchao.Page[Item]{}, serviceError(err)
	}
	if !allowed {
		return guanchao.Page[Item]{}, model.ErrUnauthorized
	}
	r, err := n.idx.Search(ctx, q.Filters)
	if err != nil && r.Completeness == "" {
		return guanchao.Page[Item]{}, err
	}
	r.Meta.Source, r.Meta.Method = n.source, model.MethodCustom
	if len(r.Records) == 0 {
		return guanchao.Page[Item]{Result: r}, nil
	}
	if err := ctx.Err(); err != nil {
		return guanchao.Page[Item]{}, err
	}
	hits, err := n.service.Match(ctx, n.catalog, q.Prompt)
	if err != nil {
		return guanchao.Page[Item]{}, serviceError(err)
	}
	if err := ctx.Err(); err != nil {
		return guanchao.Page[Item]{}, err
	}
	ids := map[content.ID]bool{}
	for _, id := range hits.IDs {
		if id.Namespace != n.catalog.Source || id.Validate() != nil {
			return guanchao.Page[Item]{}, model.ErrProtocol
		}
		ids[id] = true
	}
	r.Records = slices.DeleteFunc(r.Records, func(item model.Record[Item]) bool { return !ids[item.Value.Origin.ID] })
	if !hits.Complete {
		r.Completeness = model.Partial
		r.Failures = append(r.Failures, model.Failure{Object: n.source, Coverage: r.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)})
	}
	return guanchao.Page[Item]{Result: r}, nil
}
