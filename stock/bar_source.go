package stock

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sort"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// BarSeries 是一个标的和周期的原生记录。Dates 表示经独立核实的历史范围，不能由行数推算。
type BarSeries struct {
	ID     model.InstrumentID
	Period Period
	Dates  model.DateRange
	Rows   []BarInput
}

type barKey struct {
	id     model.InstrumentID
	period Period
}

// BarSource 按证券和周期独立保存调用方有权处理的快照。注册方式固定为 MethodCustom。
type BarSource struct {
	name      string
	collected *model.Instant
	series    map[barKey]BarSeries
}

// NewBarSource 复制记录并按交易日建索引。具体时段、单位与价格在查询时核对。
func NewBarSource(source string, series ...BarSeries) (*BarSource, error) {
	if len(series) == 0 {
		return nil, model.ErrInvalidRequest
	}
	s := &BarSource{name: source, series: make(map[barKey]BarSeries)}
	for _, entry := range series {
		k := barKey{entry.ID, entry.Period}
		_, dup := s.series[k]
		if dup || entry.ID.Validate() != nil || entry.ID.Asset != model.AssetStock || entry.Dates.Validate() != nil ||
			!entry.Period.long() && entry.Period.width() == 0 || s.meta(entry.ID, entry.Period, entry.Dates).Validate() != nil {
			return nil, model.ErrInvalidRequest
		}
		rows := make([]BarInput, len(entry.Rows))
		for i, v := range entry.Rows {
			if v.ID != entry.ID || v.Period != entry.Period || v.Date.Validate() != nil || !entry.Dates.Contains(v.Date) {
				return nil, model.NewError(model.ErrInvalidRequest, ErrBarAlignment)
			}
			rows[i] = v.clone()
		}
		slices.SortStableFunc(rows, func(a, b BarInput) int { return cmp.Compare(a.Date, b.Date) })
		entry.Rows = rows
		s.series[k] = entry
	}
	return s, nil
}

// NewCollectedBarSource 为同一批自备周期记录保留实际取得时刻，不据此推断定稿或历史可见性。
// 时刻不明时使用 NewBarSource。各行取得时间不同的资料应分开提供或由适配器注明行级 Meta。
func NewCollectedBarSource(source string, collected model.Instant, series ...BarSeries) (*BarSource, error) {
	if collected.String() == "" {
		return nil, model.ErrInvalidTime
	}
	s, err := NewBarSource(source, series...)
	if err != nil {
		return nil, err
	}
	s.collected = &collected
	return s, nil
}

func precision(p Period) model.TimePrecision {
	if p.width() != 0 {
		return model.PrecisionMinute
	}
	return model.PrecisionDate
}

func (s *BarSource) meta(id model.InstrumentID, p Period, dates model.DateRange) model.Provenance {
	return model.Provenance{Source: s.name, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: precision(p),
		Collected: copyOf(s.collected), Coverage: model.Coverage{Market: id.Market, Dates: &dates}}
}

// Depth 返回该证券和周期声明的首末交易日期范围。范围内仍可能有缺档。
func (s *BarSource) Depth(id model.InstrumentID, p Period) (model.DateRange, bool) {
	if s == nil {
		return model.DateRange{}, false
	}
	series, ok := s.series[barKey{id, p}]
	return series.Dates, ok
}

// Register 只注册有快照的场所及原生周期，不自动合成或切换路线。
func (s *BarSource) Register(c *guanchao.Client) error {
	return s.RegisterFor(c, guanchao.Local)
}

// RegisterFor 指定自备周期序列的使用环境。只开放声明的原生周期。
func (s *BarSource) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if s == nil {
		return model.ErrInvalidRequest
	}
	type route struct {
		market model.Market
		venue  model.Venue
		period Period
	}
	scopes := make(map[route]guanchao.Scope)
	for _, entry := range s.series {
		key := route{entry.ID.Market, entry.ID.Venue, entry.Period}
		dates := entry.Dates
		if old, ok := scopes[key]; ok {
			dates.Start = min(dates.Start, old.Dates.Start)
			dates.End = max(dates.End, old.Dates.End)
		}
		scopes[key] = guanchao.Scope{Market: key.market, Venue: key.venue, Asset: model.AssetStock, Granularity: string(key.period), Dates: &dates}
	}
	return guanchao.RegisterFor(c, BarEndpoint(), s.name, model.MethodCustom, slices.Collect(maps.Values(scopes)), s, env)
}

// FetchPage 按交易日选择全部来源记录。快照的实际可见性须由持有人保证。
func (s *BarSource) FetchPage(ctx context.Context, q BarRequest, cursor string) (guanchao.Page[BarInput], error) {
	var page guanchao.Page[BarInput]
	if s == nil || cursor != "" {
		return page, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return page, err
	}
	if _, err := barScope(q); err != nil {
		return page, err
	}
	page.Result.Meta = s.meta(q.ID, q.Period, q.Dates)
	series, ok := s.series[barKey{q.ID, q.Period}]
	if !ok || !series.Dates.Contains(q.Dates.Start) || !series.Dates.Contains(q.Dates.End) {
		page.Result.Completeness = model.NotCovered
		return page, nil
	}
	page.Result.Completeness = model.Complete
	first := sort.Search(len(series.Rows), func(i int) bool { return series.Rows[i].Date >= q.Dates.Start })
	for _, row := range series.Rows[first:] {
		if row.Date > q.Dates.End {
			break
		}
		if err := ctx.Err(); err != nil {
			return guanchao.Page[BarInput]{}, err
		}
		page.Result.Records = append(page.Result.Records, model.Record[BarInput]{Value: row.clone()})
	}
	return page, nil
}
