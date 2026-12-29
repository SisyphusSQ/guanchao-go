package flow

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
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

// Register 仅注册各表已有的场所，缺失报告期由查询单独说明。
func (s *HolderSource) Register(c *guanchao.Client) error {
	if s == nil || c == nil || len(s.rows) == 0 {
		return model.ErrInvalidRequest
	}
	var counts, positions []guanchao.Scope
	countVenues, positionVenues := make(map[model.Venue]bool), make(map[model.Venue]bool)
	for q := range s.rows {
		if q.Table == HolderCounts {
			countVenues[q.ID.Venue] = true
		} else {
			positionVenues[q.ID.Venue] = true
		}
	}
	for _, old := range c.Capabilities(s.meta.Source) {
		if old.Method == s.meta.Method && old.Name == "holder.positions" &&
			positionVenues[old.Scope.Venue] && old.Scope.Asset == model.AssetStock && old.Scope.Granularity == "quarter" {
			return model.ErrInvalidRequest
		}
	}
	for venue := range countVenues {
		counts = append(counts, guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "quarter"})
	}
	for venue := range positionVenues {
		positions = append(positions, guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "quarter"})
	}
	if len(counts) > 0 {
		if err := guanchao.Register(c, HolderCountsEndpoint(), s.meta.Source, s.meta.Method, counts, s); err != nil {
			return err
		}
	}
	if len(positions) > 0 {
		return guanchao.Register(c, HolderPositionsEndpoint(), s.meta.Source, s.meta.Method, positions, s)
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
