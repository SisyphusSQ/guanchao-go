package stock

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"sort"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// DailySeries 是单只股票的自有记录。Dates 必须由调用方独立确认，
// 可包括无交易的日期，不能从 Rows 首末行自动推断。
type DailySeries struct {
	ID    model.InstrumentID
	Dates model.DateRange
	Rows  []DailyInput
}

// DailySource 以只读快照查询调用方的自有数据，注册方式固定为 MethodCustom。
type DailySource struct {
	name      string
	collected *model.Instant
	series    map[model.InstrumentID]DailySeries
}

// NewDailySource 复制输入并按证券和日期建立索引。身份和日期在建表时检查，
// 取值、单位及同日冲突在 QueryDaily 中处理，以便保留区间内的其他记录。
func NewDailySource(source string, series ...DailySeries) (*DailySource, error) {
	if len(series) == 0 {
		return nil, model.ErrInvalidRequest
	}
	s := &DailySource{name: source, series: make(map[model.InstrumentID]DailySeries, len(series))}
	for _, entry := range series {
		q := DailyRequest{ID: entry.ID, Dates: entry.Dates}
		if _, err := dailyScope(q); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		if err := s.meta(q).Validate(); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		if _, ok := s.series[entry.ID]; ok {
			return nil, model.ErrInvalidRequest
		}
		rows := make([]DailyInput, len(entry.Rows))
		for i, row := range entry.Rows {
			if row.ID != entry.ID {
				return nil, fieldError("id", model.ErrInvalidInstrumentID)
			}
			if row.Date.Validate() != nil || !entry.Dates.Contains(row.Date) {
				return nil, fieldError("date", model.ErrInvalidTime)
			}
			rows[i] = row.clone()
		}
		slices.SortStableFunc(rows, func(a, b DailyInput) int { return cmp.Compare(a.Date, b.Date) })
		entry.Rows = rows
		s.series[entry.ID] = entry
	}
	return s, nil
}

// NewCollectedDailySource 为同一次取得的自有日线快照保留实际采集时刻。
// 取得时间不证明行情已定稿或在历史截点可用。时刻不明时用 NewDailySource，
// 各行取得时刻不同的资料应分批处理或通过适配器分别提供行级 Meta。
func NewCollectedDailySource(source string, collected model.Instant, series ...DailySeries) (*DailySource, error) {
	if collected.String() == "" {
		return nil, model.ErrInvalidTime
	}
	s, err := NewDailySource(source, series...)
	if err != nil {
		return nil, err
	}
	s.collected = &collected
	return s, nil
}

// Register 一次注册自有快照覆盖的交易场所。声明范围是同一场所各证券的
// 外边界，FetchPage 还会逐证券检查所请求的日期是否完整落在已知范围内。
func (s *DailySource) Register(c *guanchao.Client) error {
	return s.RegisterFor(c, guanchao.Local)
}

// RegisterFor 指定自备日线的使用环境。仍按证券分别限制日期。
func (s *DailySource) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if s == nil {
		return model.ErrInvalidRequest
	}
	type venue struct {
		market model.Market
		venue  model.Venue
	}
	scopes := make(map[venue]guanchao.Scope)
	for _, entry := range s.series {
		key := venue{entry.ID.Market, entry.ID.Venue}
		dates := entry.Dates
		if existing, ok := scopes[key]; ok {
			dates.Start = min(dates.Start, existing.Dates.Start)
			dates.End = max(dates.End, existing.Dates.End)
		}
		scopes[key] = guanchao.Scope{Market: entry.ID.Market, Venue: entry.ID.Venue, Asset: entry.ID.Asset, Granularity: "day", Dates: &dates}
	}
	return guanchao.RegisterFor(c, DailyEndpoint(), s.name, model.MethodCustom, slices.Collect(maps.Values(scopes)), s, env)
}

func (s *DailySource) meta(q DailyRequest) model.Provenance {
	return model.Provenance{Source: s.name, Method: model.MethodCustom, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Collected: copyOf(s.collected), Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}}
}

// FetchPage 按闭区间返回一页原始记录，只有空游标有效。完整空表和未覆盖是两种结果。
func (s *DailySource) FetchPage(ctx context.Context, q DailyRequest, cursor string) (guanchao.Page[DailyInput], error) {
	var page guanchao.Page[DailyInput]
	if err := ctx.Err(); err != nil {
		return page, err
	}
	if s == nil || s.series == nil || cursor != "" {
		return page, model.ErrInvalidRequest
	}
	if _, err := dailyScope(q); err != nil {
		return page, model.NewError(model.ErrInvalidRequest, err)
	}
	page.Result.Meta = s.meta(q)
	entry, ok := s.series[q.ID]
	if !ok || !entry.Dates.Contains(q.Dates.Start) || !entry.Dates.Contains(q.Dates.End) {
		page.Result.Completeness = model.NotCovered
		return page, nil
	}
	first := sort.Search(len(entry.Rows), func(i int) bool { return entry.Rows[i].Date >= q.Dates.Start })
	for _, row := range entry.Rows[first:] {
		if row.Date > q.Dates.End {
			break
		}
		if err := ctx.Err(); err != nil {
			if len(page.Result.Records) == 0 {
				return guanchao.Page[DailyInput]{}, err
			}
			kind := model.ErrCanceled
			if errors.Is(err, context.DeadlineExceeded) {
				kind = model.ErrTimeout
			}
			page.Result.Completeness = model.Partial
			page.Result.Failures = []model.Failure{{Instrument: &q.ID, Coverage: model.Coverage{
				Market: q.ID.Market, Dates: &model.DateRange{Start: row.Date, End: q.Dates.End},
			}, Err: model.NewError(kind, err)}}
			return page, nil
		}
		page.Result.Records = append(page.Result.Records, model.Record[DailyInput]{Value: row.clone()})
	}
	page.Result.Completeness = model.Complete
	return page, nil
}

// 调用方可直接请求原始页。输入和每次返回都要与快照分离。
func (d DailyInput) clone() DailyInput {
	for _, v := range []*model.Value{&d.Open, &d.High, &d.Low, &d.Close, &d.Volume, &d.Amount} {
		v.Number = copyOf(v.Number)
	}
	d.Lot = copyOf(d.Lot)
	d.Turnover = copyOf(d.Turnover)
	if d.Turnover != nil {
		d.Turnover.Number = copyOf(d.Turnover.Number)
	}
	return d
}

func copyOf[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}
