package flow

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (q HolderRequest) scope() (guanchao.Scope, error) {
	s, err := stockScope(q.ID.Venue, dayRange(q.Date), q.ID)
	if err != nil || q.Table != HolderCounts && q.Table != MajorHolders && q.Table != InstitutionHoldings ||
		!label.MatchString(q.Scope.Method) || !label.MatchString(q.Scope.Shares.Class) ||
		q.Scope.Basis != (SharePool{}) && !label.MatchString(q.Scope.Basis.Class) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	date, _ := time.Parse(time.DateOnly, string(q.Date))
	if date.Month()%3 != 0 || date.AddDate(0, 0, 1).Day() != 1 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s.Granularity = "quarter"
	return s, nil
}

func holderEndpoint(name string, counts bool) *guanchao.Endpoint[HolderRequest, HolderEdition] {
	return guanchao.NewEndpoint[HolderRequest, HolderEdition](name, func(q HolderRequest) (guanchao.Scope, error) {
		if (q.Table == HolderCounts) != counts {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return q.scope()
	})
}

var (
	holderCounts    = holderEndpoint("holder.count", true)
	holderPositions = holderEndpoint("holder.positions", false)
)

// HolderCountsEndpoint 返回未经时点筛选的股东户数原始端点。
func HolderCountsEndpoint() *guanchao.Endpoint[HolderRequest, HolderEdition] {
	ep := *holderCounts
	return &ep
}

// HolderPositionsEndpoint 返回未经时点筛选的主要股东和机构持仓原始端点。
func HolderPositionsEndpoint() *guanchao.Endpoint[HolderRequest, HolderEdition] {
	ep := *holderPositions
	return &ep
}

// HolderSource 逐表保存调用方已获权资料。每页以版本为单位，不拆分单榜。
type HolderSource struct {
	rows     map[HolderRequest][]HolderEdition
	pageSize int
	meta     model.Provenance
}

// NewHolderSource 复制自有版本。只有实际收录的证券、统计期、表与口径可查询。
func NewHolderSource(name string, pageSize int, rows ...HolderEdition) (*HolderSource, error) {
	s := &HolderSource{rows: make(map[HolderRequest][]HolderEdition), pageSize: pageSize,
		meta: model.Provenance{Source: name, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN}}}
	if pageSize < 1 || len(rows) == 0 || s.meta.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	for _, row := range rows {
		if _, err := row.scope(); err != nil {
			return nil, err
		}
		s.rows[row.HolderRequest] = append(s.rows[row.HolderRequest], row.clone())
	}
	return s, nil
}

// Register 将资料中已有的户数和持仓端点注册为本机使用。缺失报告期由查询单独说明。
func (s *HolderSource) Register(c *guanchao.Client) error {
	return s.register(c, guanchao.Local, holderCounts, holderPositions)
}

// RegisterCountsFor 为已获权环境注册股东户数，不开放持仓。
func (s *HolderSource) RegisterCountsFor(c *guanchao.Client, env guanchao.Environment) error {
	return s.register(c, env, holderCounts, nil)
}

// RegisterPositionsFor 为已获权环境注册主要股东和机构持仓，不开放户数。
// 两种名单共用持仓端点。权限不同时请在构造来源时分开资料。
func (s *HolderSource) RegisterPositionsFor(c *guanchao.Client, env guanchao.Environment) error {
	return s.register(c, env, nil, holderPositions)
}

func (s *HolderSource) register(c *guanchao.Client, env guanchao.Environment, counts, positions *holderPath) error {
	if s == nil || c == nil || len(s.rows) == 0 {
		return model.ErrInvalidRequest
	}
	countVenues, positionVenues := make(map[model.Venue]bool), make(map[model.Venue]bool)
	for q := range s.rows {
		switch {
		case q.Table == HolderCounts && counts != nil:
			countVenues[q.ID.Venue] = true
		case q.Table != HolderCounts && positions != nil:
			positionVenues[q.ID.Venue] = true
		}
	}
	if len(countVenues)+len(positionVenues) == 0 {
		return model.ErrUnsupported
	}
	// 同时注册时，先排除第二个端点冲突，避免只写入户数声明。
	if len(countVenues) > 0 && len(positionVenues) > 0 {
		for _, old := range c.Capabilities(s.meta.Source) {
			if old.Method == s.meta.Method && old.Name == "holder.positions" &&
				positionVenues[old.Scope.Venue] && old.Scope.Asset == model.AssetStock && old.Scope.Granularity == "quarter" {
				return model.ErrInvalidRequest
			}
		}
	}
	add := func(ep *holderPath, venues map[model.Venue]bool) error {
		var scopes []guanchao.Scope
		for venue := range venues {
			scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "quarter"})
		}
		return guanchao.RegisterFor(c, ep, s.meta.Source, s.meta.Method, scopes, s, env)
	}
	if len(countVenues) > 0 {
		if err := add(counts, countVenues); err != nil {
			return err
		}
	}
	if len(positionVenues) > 0 {
		return add(positions, positionVenues)
	}
	return nil
}

// FetchPage 返回请求范围内各个修订版本，包含尚未做历史时点筛选的行。
func (s *HolderSource) FetchPage(ctx context.Context, q HolderRequest, cursor string) (guanchao.Page[HolderEdition], error) {
	var page guanchao.Page[HolderEdition]
	if err := ctx.Err(); err != nil {
		return page, err
	}
	if s == nil || len(s.rows) == 0 {
		return page, model.ErrInvalidRequest
	}
	scope, err := q.scope()
	if err != nil {
		return page, err
	}
	page.Result.Meta = s.meta
	page.Result.Meta.Coverage.Dates = scope.Dates
	rows := s.rows[q]
	if len(rows) == 0 {
		page.Result.Completeness = model.NotCovered
		return page, nil
	}
	if err := readLocalPage(ctx, &page, cursor, s.pageSize, rows, func(HolderEdition) bool { return true }); err != nil {
		return guanchao.Page[HolderEdition]{}, err
	}
	return page, nil
}
