package nbs

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Series 是观潮定义的中国全国指标标识，分母和统计对象均固定。
type Series string

const (
	CPIYoY              Series = "cpi.yoy"
	CPIMoM              Series = "cpi.mom"
	PPIYoY              Series = "ppi.yoy"
	PPIMoM              Series = "ppi.mom"
	ManufacturingPMI    Series = "pmi.manufacturing"
	NonManufacturingPMI Series = "pmi.non_manufacturing"
	GDPCurrent          Series = "gdp.current" // 年初至季末现价总量
	GDPYoY              Series = "gdp.yoy"     // 年初至季末按不变价格计算的同比
)

// Point 精确指定一条序列和自然统计期末日。
type Point struct {
	Series Series
	End    model.Date
}

// IndicatorQuery 一次订阅读取多条序列。Latest 和 AsOf 必须且只能指定一项。
// AsOf 按现存公告的发布日筛选，无法证明同一公告正文没有被事后编辑。
type IndicatorQuery struct {
	Points []Point
	Latest bool
	AsOf   time.Time
}

// Definition 说明来源口径。Base 为指数基期、价格口径或扩散指数临界点，不是比率的分母。
type Definition struct {
	Series    Series
	Indicator macro.Indicator
	Frequency macro.Frequency
	Basis     macro.Basis
	Measure   macro.Measure
	Seasonal  macro.Seasonal
	Base      string
}

// Version 对应一份独立公报。ID 是国家统计局原站 docId，Published 仅精确至上海日期。
type Version struct {
	ID        string
	Kind      ReportKind
	Published model.Publication
	Value     model.Value
}

// Observation 列出本期能确认可见的最新版及其早期公告，按日期升序排列。
// 当前订阅滚动更新，不能将 Earlier 为空当作该期从未修订的证明。
type Observation struct {
	Definition Definition
	Period     model.DateRange
	Selected   Version
	Earlier    []Version
}

func (p Point) definition() (Definition, error) {
	day, err := time.Parse(time.DateOnly, string(p.End))
	if err != nil || day.Year() == 0 || day.AddDate(0, 0, 1).Day() != 1 {
		return Definition{}, macro.ErrFrequency
	}
	d := Definition{Series: p.Series, Frequency: macro.Monthly, Basis: macro.Current, Measure: macro.Level, Seasonal: macro.Unspecified}
	switch p.Series {
	case CPIYoY, CPIMoM, PPIYoY, PPIMoM:
		d.Indicator, d.Measure = macro.CPI, macro.YearOnYear
		if p.Series == PPIYoY || p.Series == PPIMoM {
			d.Indicator = macro.PPI
		}
		if p.Series == CPIMoM || p.Series == PPIMoM {
			d.Measure = macro.PreviousPeriod
		}
		switch {
		case day.Year() >= 2021 && day.Year() <= 2025:
			d.Base = "2020"
		case day.Year() >= 2026 && day.Year() <= 2030:
			d.Base = "2025"
		}
	case ManufacturingPMI, NonManufacturingPMI:
		d.Indicator, d.Seasonal, d.Base = macro.ManufacturingPMI, macro.Adjusted, "50%"
		if p.Series == NonManufacturingPMI {
			d.Indicator = macro.NonManufacturingPMI
		}
	case GDPCurrent, GDPYoY:
		if day.Month()%3 != 0 {
			return Definition{}, macro.ErrFrequency
		}
		d.Indicator, d.Frequency, d.Basis, d.Base = macro.GDP, macro.Quarterly, macro.YearToDate, "现价"
		if p.Series == GDPYoY {
			d.Measure, d.Base = macro.YearOnYear, "不变价格"
		}
	default:
		return Definition{}, macro.ErrUnknownSeries
	}
	return d, nil
}

var indicators = guanchao.NewEndpoint[IndicatorQuery, Observation]("macro.indicators", func(q IndicatorQuery) (guanchao.Scope, error) {
	if len(q.Points) == 0 || q.Latest != q.AsOf.IsZero() {
		return scope, model.ErrInvalidRequest
	}
	seen := make(map[Point]bool, len(q.Points))
	for _, p := range q.Points {
		if seen[p] {
			return scope, model.ErrInvalidRequest
		}
		seen[p] = true
		if _, err := p.definition(); err != nil {
			return scope, model.NewError(model.ErrInvalidRequest, err)
		}
	}
	return scope, nil
})

// IndicatorEndpoint 读取当前订阅中的全国 CPI、PPI、PMI 和累计 GDP。
func IndicatorEndpoint() *guanchao.Endpoint[IndicatorQuery, Observation] {
	ep := *indicators
	return &ep
}

type bulletin struct {
	Report
	body   string
	hidden bool
	err    error
}

// docId 在整个订阅内唯一。截点之后的异文不能影响早期结果。
func (b *bulletin) duplicate(asOf time.Time, seen map[string]*bulletin) bool {
	if !asOf.IsZero() && b.ID != "" {
		visible, err := b.Published.VisibleAt(asOf)
		b.hidden = !visible && err == nil
		if err != nil {
			b.err = err
		}
	}
	if b.ID == "" || b.hidden || b.err != nil {
		return false
	}
	if prev, dup := seen[b.ID]; dup {
		if prev.Report == b.Report && prev.body == b.body {
			return true
		}
		prev.err, b.err = guanchao.ErrKeyConflict, guanchao.ErrKeyConflict
	}
	seen[b.ID] = b
	return false
}

func fetchIndicators(ctx context.Context, q IndicatorQuery, cursor string) (guanchao.Page[Observation], error) {
	var page guanchao.Page[Observation]
	result := &page.Result
	rows, err := readFeed(ctx, cursor, &result.Meta)
	if err != nil {
		return page, err
	}
	groups := make(map[Point][]*bulletin)
	seen := make(map[string]*bulletin)
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		b, series := row.bulletin()
		if len(series) == 0 || b.duplicate(q.AsOf, seen) {
			continue
		}
		for _, s := range series {
			key := Point{s, b.Period.End}
			groups[key] = append(groups[key], &b)
		}
	}
	result.Completeness = model.Complete
	for _, p := range q.Points {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		meta := result.Meta
		meta.Coverage.Dates = &model.DateRange{Start: p.End, End: p.End}
		obs, problem := observe(p, groups[p])
		if obs.Selected.ID != "" {
			result.Records = append(result.Records, model.Record[Observation]{Value: obs, Meta: &meta})
		}
		if problem != nil {
			result.Completeness = model.Partial
			result.Failures = append(result.Failures, model.Failure{Object: string(p.Series), Coverage: meta.Coverage, Err: problem})
		}
	}
	if len(result.Records) == 0 {
		result.Completeness = model.Failed
	}
	return page, nil
}

func observe(p Point, group []*bulletin) (Observation, *model.QueryError) {
	var out Observation
	if len(group) == 0 {
		return out, model.NewError(model.ErrNotCovered, macro.ErrPeriod)
	}
	d, _ := p.definition()
	if d.Base == "" {
		return out, model.NewError(model.ErrNotCovered, macro.ErrUnknownSeries)
	}
	versions := make([]Version, 0, len(group))
	for _, b := range group {
		if b.hidden {
			continue
		}
		if b.err != nil {
			kind := model.ErrData
			if k, ok := b.err.(model.ErrorKind); ok {
				kind = k
			}
			return out, model.NewError(kind, b.err)
		}
		value, err := b.value(p.Series)
		if err != nil {
			return out, err
		}
		versions = append(versions, Version{ID: b.ID, Kind: b.Kind, Published: b.Published, Value: value})
	}
	if len(versions) == 0 {
		if d.Indicator == macro.GDP && !slices.ContainsFunc(group, func(b *bulletin) bool { return b.Kind == GDPPreliminary }) {
			return out, model.NewError(model.ErrNotCovered, macro.ErrArchive)
		}
		return out, model.NewError(model.ErrNotCovered, macro.ErrUnpublished)
	}
	slices.SortFunc(versions, func(a, b Version) int { return cmp.Compare(a.Published.Day, b.Published.Day) })
	for i := 1; i < len(versions); i++ {
		if versions[i-1].Published.Day == versions[i].Published.Day || versions[i].Kind != GDPFinal && versions[i].Kind != GDPRevision {
			return out, model.NewError(model.ErrData, model.ErrVersionConflict)
		}
	}
	last := len(versions) - 1
	out = Observation{Definition: d, Period: group[0].Period, Selected: versions[last], Earlier: versions[:last:last]}
	if d.Indicator == macro.GDP && versions[0].Kind != GDPPreliminary {
		return out, model.NewError(model.ErrNotCovered, macro.ErrArchive)
	}
	return out, nil
}
