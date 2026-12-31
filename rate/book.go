package rate

import (
	"fmt"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Basis 保存来源给出的年化口径。AnnualOnly 表示未说明日数基础。
type Basis string

const (
	AnnualOnly Basis = "annual"
	Actual360  Basis = "act/360"
	Actual365  Basis = "act/365"
)

// Definition 是一个来源版本内的产品期限定义。Valid 是该期限有资料依据的可用期。
type Definition struct {
	Product   Product
	Tenor     Tenor
	Code      string
	Edition   string
	Valid     model.DateRange
	Basis     Basis
	Reference string
}

// Quote 是一个适用日的一个版本。Published 是首次披露时间，修订版另列 Revised。
// Raw 保留原始年化文本（含尾零），Unit 明确百分数、比率或基点。
type Quote struct {
	Date      model.Date
	Published model.Publication
	Revised   *model.Publication
	Version   string
	Reference string
	Raw       string
	Unit      model.Unit
}

// Series 把期限定义与各适用日的实际发布分开，缺报不生成报价。
type Series struct {
	Definition Definition
	Quotes     []Quote
}

// State 是有证据的当日计划或不发布事实。
type State string

const (
	Due           State = "due"
	Holiday       State = "holiday"
	NoPublication State = "no_publication"
)

// Day 按产品保存发布安排，Known 为该安排公开时点。只有 Due 需要 Planned。
type Day struct {
	Product   Product
	Date      model.Date
	State     State
	Known     model.Publication
	Planned   *model.Instant
	Reference string
}

// Data 是调用者已核实来源和使用范围的自有资料。无日程时仍能查询实际公开的值。
type Data struct {
	Series []Series
	Days   []Day
}

type key struct {
	product Product
	tenor   Tenor
}
type dayKey struct {
	product Product
	date    model.Date
}
type sequence struct {
	def    Definition
	values map[model.Date][]Fixing
}

// Book 是只读的报价及发布安排索引。
type Book struct {
	source string
	series map[key][]sequence
	days   map[dayKey]Day
}

func cloneInstant(at *model.Instant) *model.Instant {
	if at == nil {
		return nil
	}
	t := *at
	return &t
}

func (d Day) clone() Day {
	d.Known.At = cloneInstant(d.Known.At)
	d.Planned = cloneInstant(d.Planned)
	return d
}

func (q Quote) clone() Quote {
	q.Published.At = cloneInstant(q.Published.At)
	if q.Revised != nil {
		r := *q.Revised
		r.At = cloneInstant(r.At)
		q.Revised = &r
	}
	return q
}

func (q Quote) times() model.VersionTimes {
	return model.VersionTimes{Effective: q.Date, Published: q.Published, Revised: q.Revised}
}

func (d Day) valid() bool {
	if d.Date.Validate() != nil || strings.TrimSpace(d.Reference) == "" {
		return false
	}
	if _, err := d.Known.DatesIn("Asia/Shanghai"); err != nil {
		return false
	}
	switch d.State {
	case Holiday, NoPublication:
		return d.Planned == nil
	case Due:
		if d.Planned == nil || d.Planned.String() == "" {
			return false
		}
		date, err := model.DateAt(d.Planned.Time(), "Asia/Shanghai")
		return err == nil && date == d.Date
	}
	return false
}

var repoCodes = map[string]key{
	"FR001": {FR, Overnight}, "FR007": {FR, OneWeek}, "FR014": {FR, TwoWeeks},
	"FDR001": {FDR, Overnight}, "FDR007": {FDR, OneWeek}, "FDR014": {FDR, TwoWeeks},
}

func (d Definition) valid() bool {
	if d.Valid.Validate() != nil || strings.TrimSpace(d.Code) == "" || strings.TrimSpace(d.Edition) == "" || strings.TrimSpace(d.Reference) == "" {
		return false
	}
	if d.Basis != AnnualOnly && d.Basis != Actual360 && d.Basis != Actual365 {
		return false
	}
	// 明示常用定盘代码时不接受相反的映射，自有别名仍按来源留存。
	if k, ok := repoCodes[strings.ToUpper(strings.TrimSpace(d.Code))]; ok && k != (key{d.Product, d.Tenor}) {
		return false
	}
	_, err := Describe(d.Product, d.Tenor, d.Valid.Start)
	return err == nil
}

func provenance(source string, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodCustom, Coverage: model.Coverage{Market: model.MarketCN, Dates: dates}, Precision: model.PrecisionDate, Origin: model.OriginRaw}
}

// NewBook 校验自有产品目录、非重叠适用期、日程和所有版本后构建索引。
// 查询以产品和期限为键，保留来源原码。任何错误都不返回半成品。
func NewBook(source string, data Data) (*Book, error) {
	if provenance(source, nil).Validate() != nil || len(data.Series) == 0 {
		return nil, model.ErrInvalidRequest
	}
	if builtin.Reserved(source) {
		return nil, model.ErrUnsupported
	}
	b := &Book{source: source, series: make(map[key][]sequence), days: make(map[dayKey]Day)}
	for i, d := range data.Days {
		k := dayKey{d.Product, d.Date}
		_, exists := b.days[k]
		if exists || !d.valid() || d.Product.capability() == "" {
			return nil, fmt.Errorf("day %d: %w", i, model.ErrData)
		}
		b.days[k] = d.clone()
	}
	for i, s := range data.Series {
		if err := b.add(s); err != nil {
			return nil, fmt.Errorf("series %d: %w", i, err)
		}
	}
	return b, nil
}

func (b *Book) add(s Series) error {
	d := s.Definition
	if !d.valid() {
		return model.ErrData
	}
	k := key{d.Product, d.Tenor}
	for _, prev := range b.series[k] {
		if prev.def.Valid.End >= d.Valid.Start && d.Valid.End >= prev.def.Valid.Start {
			return model.ErrData
		}
	}
	seq := sequence{def: d, values: make(map[model.Date][]Fixing)}
	for i, q := range s.Quotes {
		if err := b.addQuote(seq, q); err != nil {
			return fmt.Errorf("quote %d: %w", i, err)
		}
	}
	b.series[k] = append(b.series[k], seq)
	return nil
}

func (b *Book) addQuote(seq sequence, q Quote) error {
	d := seq.def
	if !d.Valid.Contains(q.Date) || strings.TrimSpace(q.Version) == "" || strings.TrimSpace(q.Reference) == "" {
		return model.ErrData
	}
	rule, err := Describe(d.Product, d.Tenor, q.Date)
	if err != nil {
		return model.ErrData
	}
	if day, ok := b.days[dayKey{d.Product, q.Date}]; ok && day.State != Due {
		return model.ErrData
	}
	// 首发只有日期时可能跨上海两日，更正仍不能早于适用日。
	for _, release := range []*model.Publication{&q.Published, q.Revised} {
		if release == nil {
			continue
		}
		window, err := release.DatesIn("Asia/Shanghai")
		if err != nil {
			return model.NewError(model.ErrData, err)
		}
		if window.End < q.Date {
			return model.NewError(model.ErrData, model.ErrInvalidTime)
		}
	}
	if q.Revised != nil {
		if _, err := model.LatestPublished([]model.VersionTimes{q.times()}); err != nil {
			return model.NewError(model.ErrData, err)
		}
	}
	if q.Unit != model.UnitPercent && q.Unit != model.UnitRatio && q.Unit != model.UnitBasisPoint {
		return model.ErrInvalidUnit
	}
	v, err := model.ParseValue(q.Raw, q.Unit, "")
	if err != nil || v.Number == nil {
		return model.NewError(model.ErrData, err)
	}
	for _, previous := range seq.values[q.Date] {
		if previous.Quote.Version == q.Version {
			return model.NewError(model.ErrData, model.ErrVersionConflict)
		}
	}
	seq.values[q.Date] = append(seq.values[q.Date], Fixing{Definition: d, Rule: rule, Quote: q.clone(), Value: v})
	return nil
}
