package index

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Directory 是一个来源下不可变的指数文件，所有查询均为内存读取。
type Directory struct {
	source string
	keys   []Key
	data   map[Key]entry
}

type entry struct {
	info       Info
	statistics string
	daily      history[Bar]
	values     map[Basis]history[Ratios]
	members    []MemberFile
	weights    []WeightFile
}

type history[T observation] struct {
	window Window
	rows   map[model.Date][]T
}

// Read 读取用户自备的 []Series JSON。严格核对列名、代码、口径和范围。
// 文件中各项独立，遇到同一完整身份的多项声明时不自动拼接。
func Read(source string, input io.Reader) (*Directory, error) {
	if input == nil {
		return nil, model.ErrInvalidRequest
	}
	decoder := json.NewDecoder(input)
	var items []fileSeries
	if err := decoder.Decode(&items); err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, model.ErrParse
	}
	if len(items) == 0 {
		return nil, model.ErrInvalidRequest
	}
	d := &Directory{source: source, data: make(map[Key]entry, len(items))}
	for i, s := range items {
		k := s.Info.Key
		if s.Info.Name == "" {
			return nil, model.NewError(model.ErrData, fmt.Errorf("%w at item %d name: %w", ErrInvalidSeries, i+1, ErrMissingField))
		}
		prev, duplicate := d.data[k]
		if duplicate && given(s.Info.Publisher) && given(prev.info.Publisher) && s.Info.Publisher != prev.info.Publisher {
			return nil, model.NewError(model.ErrData, fmt.Errorf("%w at item %d: %w", ErrInvalidSeries, i+1, model.ErrVersionConflict))
		}
		e, err := s.build()
		if duplicate || err != nil {
			return nil, model.NewError(model.ErrData, fmt.Errorf("%w at item %d", ErrInvalidSeries, i+1))
		}
		d.keys = append(d.keys, k)
		d.data[k] = e
	}
	first := items[0].Info
	if d.meta(first.Key.Market, first.Effective.Start, first.Effective.End).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	return d, nil
}

func (s Series) build() (entry, error) {
	i := s.Info
	if i.Key.Validate() != nil || !given(i.Name) || !given(i.Scope) || !i.Evidence.valid() || i.Effective.Validate() != nil {
		return entry{}, ErrInvalidSeries
	}
	if i.Publisher != "" && !given(i.Publisher) || i.BaseDate != "" && i.BaseDate.Validate() != nil || i.History != nil && i.History.Validate() != nil {
		return entry{}, ErrInvalidSeries
	}
	for _, a := range i.AliasPeriods {
		if a.Effective.Validate() != nil || !i.Effective.Contains(a.Effective.Start) || !i.Effective.Contains(a.Effective.End) || !a.Evidence.valid() ||
			a.Name == "" && a.ID == nil || a.Name != "" && !given(a.Name) ||
			a.ID != nil && (a.ID.Validate() != nil || a.ID.Market != i.Key.Market || a.ID.Asset != model.AssetIndex) {
			return entry{}, ErrInvalidSeries
		}
	}
	for _, a := range i.Aliases {
		if a.Validate() != nil || a.Market != i.Key.Market || a.Asset != model.AssetIndex {
			return entry{}, ErrInvalidSeries
		}
	}
	e := entry{info: i, values: map[Basis]history[Ratios]{}}
	if q := s.Daily; q != nil {
		if !given(q.Statistics) {
			return entry{}, ErrInvalidSeries
		}
		h, err := buildHistory(q.Window, q.Rows, i)
		if err != nil {
			return entry{}, err
		}
		e.daily, e.statistics = h, q.Statistics
	}
	for _, v := range s.Valuations {
		if _, duplicate := e.values[v.Basis]; duplicate || !v.Basis.valid() {
			return entry{}, ErrInvalidSeries
		}
		h, err := buildHistory(v.Window, v.Rows, i)
		if err != nil {
			return entry{}, err
		}
		e.values[v.Basis] = h
	}
	if !s.validComposition() {
		return entry{}, ErrInvalidSeries
	}
	e.members, e.weights = s.Members, s.Weights
	return e, nil
}

type observation interface {
	stamp() (model.Date, Evidence)
	release() observation
	valid() bool
}

func buildHistory[T observation](w Window, rows []T, i Info) (history[T], error) {
	if w.Dates.Validate() != nil || !i.Effective.Contains(w.Dates.Start) || !i.Effective.Contains(w.Dates.End) ||
		w.Snapshot && w.Dates.Start != w.Dates.End {
		return history[T]{}, ErrInvalidSeries
	}
	var zone *time.Location
	if i.Key.Market == model.MarketCN {
		var err error
		zone, err = time.LoadLocation("Asia/Shanghai")
		if err != nil {
			return history[T]{}, err
		}
	}
	h := history[T]{window: w, rows: map[model.Date][]T{}}
	for _, v := range rows {
		day, evidence := v.stamp()
		if day.Validate() != nil || !w.Dates.Contains(day) || !evidence.valid() || !v.valid() || !evidence.onOrAfter(day, zone) {
			return history[T]{}, ErrInvalidSeries
		}
		// 只排除采集时刻。原值精度、单位、缺失状态、文件版本或披露依据不同均独立保留。
		prior := slices.IndexFunc(h.rows[day], func(prev T) bool {
			return reflect.DeepEqual(prev.release(), v.release())
		})
		if prior < 0 {
			h.rows[day] = append(h.rows[day], v)
			continue
		}
		_, prev := h.rows[day][prior].stamp()
		// 同一瞬间有不同偏移或小数精度时，按原文字典序选取，避免依赖输入顺序。
		a, b := evidence.Collected, prev.Collected
		if cmp := a.Time().Compare(b.Time()); cmp < 0 || cmp == 0 && a.String() < b.String() {
			h.rows[day][prior] = v
		}
	}
	return h, nil
}

func (b Bar) stamp() (model.Date, Evidence)    { return b.Day, b.Evidence }
func (v Ratios) stamp() (model.Date, Evidence) { return v.Day, v.Evidence }

func (b Bar) release() observation {
	b.Evidence.Collected = model.Instant{}
	return b
}

func (v Ratios) release() observation {
	v.Evidence.Collected = model.Instant{}
	return v
}

func (b Bar) valid() bool {
	for _, p := range []*model.Decimal{b.Open, b.High, b.Low, b.Close} {
		if p != nil && (p.Sign() <= 0 || b.Low != nil && p.Cmp(*b.Low) < 0 || b.High != nil && p.Cmp(*b.High) > 0) {
			return false
		}
	}
	if v := b.Volume; v != nil {
		if v.Validate() != nil || v.Unit != model.UnitShare && v.Unit != model.UnitLot || v.Number != nil && v.Number.Sign() < 0 {
			return false
		}
	}
	if a := b.Amount; a != nil {
		if a.Validate() != nil || a.Currency == "" || a.Number != nil && a.Number.Sign() < 0 {
			return false
		}
	}
	return true
}

func (v Ratios) valid() bool {
	y := v.DividendYield
	return y == nil || y.Validate() == nil && (y.Unit == model.UnitPercent || y.Unit == model.UnitRatio || y.Unit == model.UnitBasisPoint)
}

// 只检查已实现的日线和估值，目录可以提前公告。不对其他市场套用境内时区。
func (e Evidence) onOrAfter(day model.Date, zone *time.Location) bool {
	if zone == nil {
		return true
	}
	start, err := time.ParseInLocation(time.DateOnly, string(day), zone)
	if err != nil || e.Collected.Time().Before(start) {
		return false
	}
	if at := e.Published.At; at != nil {
		return !at.Time().Before(start)
	}
	// 日期级披露以发布地为准。若在境内业务日开始时已确定可见，整段披露窗口都在此前。
	alreadyVisible, err := e.Published.VisibleAt(start)
	return !alreadyVisible && (err == nil || err == model.ErrTimeUncertain)
}
