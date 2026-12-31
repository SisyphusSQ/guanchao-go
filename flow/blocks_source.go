package flow

import (
	"context"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// BlockRequest 选择一个场所和交易日期闭区间。ID 零值表示该场所全部股票。
type BlockRequest struct {
	Venue model.Venue
	Dates model.DateRange
	ID    model.InstrumentID
}

func (q BlockRequest) scope() (guanchao.Scope, error) {
	return stockScope(q.Venue, q.Dates, q.ID)
}

func (q BlockRequest) matches(b BlockInput) bool {
	return q.Venue == b.ID.Venue && q.Dates.Contains(b.Date) && (q.ID == (model.InstrumentID{}) || q.ID == b.ID)
}

var blocksEndpoint = guanchao.NewEndpoint[BlockRequest, BlockInput]("block.trades", BlockRequest.scope)

// BlocksEndpoint 用于注册和读取原始页。披露时点、去重及量额复核请用 QueryBlocks。
func BlocksEndpoint() *guanchao.Endpoint[BlockRequest, BlockInput] { ep := *blocksEndpoint; return &ep }

// BlockSeries 是一个场所指定交易日期内的获权披露。摘录时 Complete 保持 false。
type BlockSeries struct {
	Venue    model.Venue
	Dates    model.DateRange
	Complete bool
	Rows     []BlockInput
}

// BlockSource 对一份自备资料提供市场与单票分页查询。
type BlockSource struct {
	series   BlockSeries
	pageSize int
	meta     model.Provenance
}

// NewBlockSource 创建单场所只读数据源。不同场所可在同一客户端注册同名来源。
func NewBlockSource(name string, pageSize int, series BlockSeries) (*BlockSource, error) {
	meta := model.Provenance{Source: name, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN}}
	q := BlockRequest{Venue: series.Venue, Dates: series.Dates}
	if _, err := q.scope(); err != nil || meta.Validate() != nil || pageSize < 1 {
		return nil, model.ErrInvalidRequest
	}
	series.Rows = slices.Clone(series.Rows)
	for i, b := range series.Rows {
		if !q.matches(b) || b.ID.Validate() != nil || b.ID.Asset != model.AssetStock || b.Date.Validate() != nil {
			return nil, model.ErrInvalidRequest
		}
		series.Rows[i] = b.clone()
	}
	return &BlockSource{series: series, pageSize: pageSize, meta: meta}, nil
}

// Register 按实际场所、日期范围注册自备数据。
func (s *BlockSource) Register(c *guanchao.Client) error {
	return s.RegisterFor(c, guanchao.Local)
}

// RegisterFor 为已获权的大宗交易资料显式声明处理环境，不访问网络。
func (s *BlockSource) RegisterFor(c *guanchao.Client, environments guanchao.Environment) error {
	if s == nil || c == nil {
		return model.ErrInvalidRequest
	}
	q := BlockRequest{Venue: s.series.Venue, Dates: s.series.Dates}
	scope, err := q.scope()
	if err != nil {
		return err
	}
	return guanchao.RegisterFor(c, BlocksEndpoint(), s.meta.Source, s.meta.Method, []guanchao.Scope{scope}, s, environments)
}

// FetchPage 只按交易日期与证券选行，原始重复行在此保留。
func (s *BlockSource) FetchPage(ctx context.Context, q BlockRequest, cursor string) (guanchao.Page[BlockInput], error) {
	var p guanchao.Page[BlockInput]
	if err := ctx.Err(); err != nil {
		return p, err
	}
	if s == nil || s.pageSize < 1 {
		return p, model.ErrInvalidRequest
	}
	if _, err := q.scope(); err != nil {
		return p, err
	}
	p.Result.Meta = s.meta
	p.Result.Meta.Coverage.Dates = &q.Dates
	a := s.series
	if q.Venue != a.Venue || !a.Dates.Contains(q.Dates.Start) || !a.Dates.Contains(q.Dates.End) {
		p.Result.Completeness = model.NotCovered
		return p, nil
	}
	if err := readLocalPage(ctx, &p, cursor, s.pageSize, a.Rows, q.matches); err != nil {
		return guanchao.Page[BlockInput]{}, err
	}
	if p.Next == "" && !a.Complete {
		p.Result.Completeness = model.Partial
		p.Result.Failures = []model.Failure{{Coverage: p.Result.Meta.Coverage, Object: string(q.Venue), Err: model.NewError(model.ErrNotCovered, ErrBlockCoverage)}}
	}
	return p, nil
}
