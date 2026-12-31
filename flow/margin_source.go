package flow

import (
	"context"
	"maps"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MarginRequest 限定单个场所和交易日期。单标的只适用于明细，汇总端点要求 Total 为真。
type MarginRequest struct {
	Venue model.Venue
	Date  model.Date
	ID    model.InstrumentID
	Total bool
}

func (q MarginRequest) scope() (guanchao.Scope, error) {
	single := q.ID != (model.InstrumentID{})
	if !validVenue(q.Venue) || q.Date.Validate() != nil || single && (q.Total || q.ID.Validate() != nil || q.Venue != q.ID.Venue || marginUnit(q.ID) == "") {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	dates := dayRange(q.Date)
	return guanchao.Scope{Market: model.MarketCN, Venue: q.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &dates}, nil
}

func (q MarginRequest) matches(m MarginInput) bool {
	if m.Venue != q.Venue || m.Date != q.Date || q.Total != (m.ID == nil) || !label.MatchString(m.Scope.Code) || m.Scope.Currency.Validate() != nil {
		return false
	}
	return q.Total || m.ID.Venue == q.Venue && m.ID.Validate() == nil && marginUnit(*m.ID) != "" && (q.ID == (model.InstrumentID{}) || q.ID == *m.ID)
}

func marginEndpoint(name string, total bool) *guanchao.Endpoint[MarginRequest, MarginInput] {
	return guanchao.NewEndpoint[MarginRequest, MarginInput](name, func(q MarginRequest) (guanchao.Scope, error) {
		if q.Total != total {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return q.scope()
	})
}

var (
	marginDetail = marginEndpoint("margin.detail", false)
	marginTotal  = marginEndpoint("margin.total", true)
)

// MarginDetailEndpoint 返回原始两融明细端点。版本选择请用 QueryMargin。
func MarginDetailEndpoint() *guanchao.Endpoint[MarginRequest, MarginInput] {
	ep := *marginDetail
	return &ep
}

// MarginTotalEndpoint 返回来源实报的市场总表端点。
func MarginTotalEndpoint() *guanchao.Endpoint[MarginRequest, MarginInput] {
	ep := *marginTotal
	return &ep
}

// MarginSeries 指定一个场所一天的获权资料。明细和总表各自声明覆盖。
// 空切片且未声明完整表示没有该份资料。
type MarginSeries struct {
	Venue                           model.Venue
	Date                            model.Date
	Details, Totals                 []MarginInput
	DetailsComplete, TotalsComplete bool
}

// MarginSource 为市场明细、单票明细和已有总表提供只读分页。
type MarginSource struct {
	sets     map[model.Venue]map[model.Date]MarginSeries
	meta     model.Provenance
	pageSize int
}

// NewMarginSource 复制已经有权处理的单日资料。历史缺日不从相邻日期填补。
func NewMarginSource(name string, pageSize int, sets ...MarginSeries) (*MarginSource, error) {
	s := &MarginSource{sets: make(map[model.Venue]map[model.Date]MarginSeries), pageSize: pageSize,
		meta: model.Provenance{Source: name, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN}}}
	if s.meta.Validate() != nil || pageSize < 1 || len(sets) == 0 {
		return nil, model.ErrInvalidRequest
	}
	for _, part := range sets {
		q := MarginRequest{Venue: part.Venue, Date: part.Date}
		if _, err := q.scope(); err != nil {
			return nil, err
		}
		if s.sets[part.Venue] == nil {
			s.sets[part.Venue] = make(map[model.Date]MarginSeries)
		}
		if _, exists := s.sets[part.Venue][part.Date]; exists {
			return nil, model.ErrInvalidRequest
		}
		for i, rows := range []*[]MarginInput{&part.Details, &part.Totals} {
			q.Total = i == 1
			*rows = slices.Clone(*rows)
			for j, b := range *rows {
				if !q.matches(b) {
					return nil, model.ErrInvalidRequest
				}
				(*rows)[j] = b.clone()
			}
		}
		s.sets[part.Venue][part.Date] = part
	}
	return s, nil
}

// Register 在查询开始前为各场所注册相互独立的明细和总表路径。
func (s *MarginSource) Register(c *guanchao.Client) error {
	return s.RegisterFor(c, guanchao.Local)
}

// RegisterFor 明确已获权资料在调用者环境中的使用范围，不自行取数。
func (s *MarginSource) RegisterFor(c *guanchao.Client, environments guanchao.Environment) error {
	if s == nil || c == nil || len(s.sets) == 0 {
		return model.ErrInvalidRequest
	}
	for _, existing := range c.Capabilities(s.meta.Source) {
		if s.sets[existing.Scope.Venue] != nil && existing.Method == model.MethodCustom && existing.Name == "margin.total" &&
			existing.Scope.Granularity == "day" && existing.Scope.Asset == "" {
			return model.ErrInvalidRequest
		}
	}
	var details, totals []guanchao.Scope
	for _, v := range slices.Sorted(maps.Keys(s.sets)) {
		days := slices.Sorted(maps.Keys(s.sets[v]))
		dates := model.DateRange{Start: days[0], End: days[len(days)-1]}
		scope := guanchao.Scope{Market: model.MarketCN, Venue: v, Dates: &dates, Granularity: "day"}
		totals = append(totals, scope)
		for _, a := range []model.AssetClass{"", model.AssetStock, model.AssetETF, model.AssetFund} {
			scope.Asset = a
			details = append(details, scope)
		}
	}
	if err := guanchao.RegisterFor(c, MarginDetailEndpoint(), s.meta.Source, s.meta.Method, details, s, environments); err != nil {
		return err
	}
	return guanchao.RegisterFor(c, MarginTotalEndpoint(), s.meta.Source, s.meta.Method, totals, s, environments)
}

// FetchPage 从原始快照按场所、交易日和可选的标的取页。保留同一证券的各版本。
func (s *MarginSource) FetchPage(ctx context.Context, q MarginRequest, cursor string) (guanchao.Page[MarginInput], error) {
	var p guanchao.Page[MarginInput]
	if err := ctx.Err(); err != nil {
		return p, err
	}
	if s == nil || s.pageSize <= 0 {
		return p, model.ErrInvalidRequest
	}
	scope, err := q.scope()
	if err != nil {
		return p, err
	}
	p.Result.Meta = s.meta
	p.Result.Meta.Coverage.Dates = scope.Dates
	set := s.sets[q.Venue][q.Date]
	rows, complete := set.Details, set.DetailsComplete
	if q.Total {
		rows, complete = set.Totals, set.TotalsComplete
	}
	if len(rows) == 0 && !complete {
		p.Result.Completeness = model.NotCovered
		return p, nil
	}
	if err := readLocalPage(ctx, &p, cursor, s.pageSize, rows, q.matches); err != nil {
		return guanchao.Page[MarginInput]{}, err
	}
	if p.Next == "" && !complete {
		p.Result.Completeness = model.Partial
		p.Result.Failures = []model.Failure{{Object: string(q.Venue), Coverage: p.Result.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrMarginCoverage)}}
	}
	return p, nil
}
