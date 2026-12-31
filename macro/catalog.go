// Package macro 按来源、统计口径、观察期和公布版本查询宏观数据。
// 仅处理使用者有权使用的输入，不自动取数、插值、换基或季调。
package macro

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Indicator 是统计对象。调用方可以另行定义不冲突的指标名，来源代码单独保留。
type Indicator string

const (
	GDP                 Indicator = "gdp" // 国内生产总值
	CPI                 Indicator = "cpi" // 居民消费价格
	PPI                 Indicator = "ppi" // 工业生产者价格
	ManufacturingPMI    Indicator = "manufacturing_pmi"
	NonManufacturingPMI Indicator = "non_manufacturing_pmi"
	IndustrialOutput    Indicator = "industrial_output"
	Investment          Indicator = "investment"
	RetailSales         Indicator = "retail_sales"
	Employment          Indicator = "employment"
	Imports             Indicator = "imports"
	Exports             Indicator = "exports"
	TradeTotal          Indicator = "trade_total" // 来源直接报告的进出口合计
)

// Frequency 仅支持自然月、季、年，不将年末观测值自动视为四季度值。
type Frequency string

const (
	Monthly   Frequency = "month"
	Quarterly Frequency = "quarter"
	Annual    Frequency = "year"
)

// Basis 指一个观测值实际描述的期间。
type Basis string

const (
	Current    Basis = "current"      // 当月、当季或当年
	YearToDate Basis = "year_to_date" // 年初至当期期末
	AtEnd      Basis = "at_end"       // 期末存量
)

// Measure 区分原值与来源直接公布的变动率，不在查询时反推。
type Measure string

const (
	Level          Measure = "level"
	YearOnYear     Measure = "year_on_year"
	PreviousPeriod Measure = "previous_period"
)

// Seasonal 是来源采用的季节调整方式。
type Seasonal string

const (
	Adjusted    Seasonal = "adjusted"
	Unadjusted  Seasonal = "unadjusted"
	Unspecified Seasonal = "unspecified"
)

// Archive 标明来源能否支持严格历史查询。
type Archive string

const (
	Vintages   Archive = "vintages"    // 输入含相应期间的已知版本链
	LatestOnly Archive = "latest_only" // 仅存终值，不能据此推断当时可知的版本
)

var (
	ErrUnknownSeries = errors.New("unknown macro series")
	ErrFrequency     = errors.New("incompatible observation frequency")
	ErrArchive       = errors.New("historical releases unavailable")
	ErrPeriod        = errors.New("missing observation period")
	ErrUnpublished   = errors.New("observation not yet published")
	ErrMissingValue  = errors.New("published observation has no value")
	ErrRevision      = errors.New("inconsistent revision chain")
)

// Key 在单一来源内唯一定位一条序列。Code 是来源代码，Component 是分项、规模等口径。
// 更名、分类或基期改变时另给 Edition，不用相似的中文名自动续接。
type Key struct {
	Market                   model.Market
	Region                   string
	Indicator                Indicator
	Code, Component, Edition string
	Frequency                Frequency
	Basis                    Basis
	Measure                  Measure
	Seasonal                 Seasonal
}

func (k Key) valid() bool {
	return (model.Coverage{Market: k.Market}).Validate() == nil && strings.TrimSpace(k.Region) != "" &&
		strings.TrimSpace(string(k.Indicator)) != "" && strings.TrimSpace(k.Code) != "" && strings.TrimSpace(k.Edition) != "" &&
		k.Frequency.months() != 0 && (k.Basis == Current || k.Basis == YearToDate || k.Basis == AtEnd) &&
		(k.Measure == Level || k.Measure == YearOnYear || k.Measure == PreviousPeriod) &&
		(k.Seasonal == Adjusted || k.Seasonal == Unadjusted || k.Seasonal == Unspecified)
}

// Definition 对应一个固定统计口径。Ends 限定来源可证明的首末观察期末日。
// Base 记录不变价、基期、现价等依据，Method 保留范围和分类说明。
type Definition struct {
	Key
	Name, Publisher, Zone string
	Base, Method          string
	Unit                  model.Unit
	Currency              model.Currency
	Archive               Archive
	Ends                  model.DateRange
}

func (d Definition) validate() error {
	if !d.Key.valid() || strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Publisher) == "" ||
		strings.TrimSpace(d.Base) == "" || strings.TrimSpace(d.Method) == "" ||
		d.Archive != Vintages && d.Archive != LatestOnly || d.Ends.Validate() != nil {
		return model.ErrInvalidRequest
	}
	if !d.Frequency.end(d.Ends.Start) || !d.Frequency.end(d.Ends.End) {
		return ErrFrequency
	}
	if d.Measure != Level && d.Unit != model.UnitPercent && d.Unit != model.UnitRatio && d.Unit != model.UnitBasisPoint {
		return model.ErrUnitMismatch
	}
	if _, err := model.DateAt(time.Unix(0, 0), d.Zone); err != nil {
		return err
	}
	return (model.Value{Unit: d.Unit, Currency: d.Currency, Missing: model.MissingEmpty}).Validate()
}

// Release 保留本版的实际披露时间。首次披露的 Replaces 为空，后续版本指向直接前一版。
// 只有终值且缺少披露时间时 Published 可留空，仍须有版本及依据。
type Release struct {
	End                          model.Date
	Published                    model.Publication
	Version, Replaces, Reference string
	Value                        model.Value
}

func (r Release) clone() Release {
	if r.Published.At != nil {
		v := *r.Published.At
		r.Published.At = &v
	}
	if r.Value.Number != nil {
		n := *r.Value.Number
		r.Value.Number = &n
	}
	return r
}

// Series 汇集一条序列的完整定义与可获得的各期记录。
type Series struct {
	Definition
	Releases []Release
}

type sequence struct {
	Definition
	byEnd map[model.Date][]Release
}

// Catalog 冻结一组同来源的不同序列，支持并发只读查询。
type Catalog struct {
	source string
	method model.Method
	keys   []Key
	data   map[Key]sequence
}

// NewCatalog 建立自有结构化资料的目录。重复定义和断裂的版本关系在建库时报告。
func NewCatalog(source string, input []Series) (*Catalog, error) {
	if strings.EqualFold(source, PMISource) {
		return nil, model.ErrUnsupported
	}
	return build(source, model.MethodCustom, input)
}

func build(source string, method model.Method, input []Series) (*Catalog, error) {
	c := &Catalog{source: source, method: method, data: make(map[Key]sequence)}
	if len(input) == 0 {
		return nil, model.ErrInvalidRequest
	}
	for i, s := range input {
		if err := s.Definition.validate(); err != nil {
			return nil, fmt.Errorf("series %d: %w", i, err)
		}
		if c.meta(s.Market, s.Ends).Validate() != nil {
			return nil, model.ErrInvalidRequest
		}
		if _, dup := c.data[s.Key]; dup {
			return nil, model.NewError(model.ErrData, model.ErrVersionConflict)
		}
		seq := sequence{Definition: s.Definition, byEnd: make(map[model.Date][]Release)}
		for j, r := range s.Releases {
			if err := seq.add(r); err != nil {
				return nil, fmt.Errorf("series %d release %d: %w", i, j, model.NewError(model.ErrData, err))
			}
		}
		for day, versions := range seq.byEnd {
			chain, err := order(versions, s.Archive)
			if err != nil {
				return nil, fmt.Errorf("series %d end %s: %w", i, day, model.NewError(model.ErrData, err))
			}
			seq.byEnd[day] = chain
		}
		c.keys = append(c.keys, s.Key)
		c.data[s.Key] = seq
	}
	return c, nil
}

// Filter 的非空字段要求精确匹配。Name 是展示名，不能代替来源代码和版本。
type Filter struct {
	Key
	Name string
}

// Find 按输入目录顺序返回匹配的定义。无匹配时返回空切片。
func (c *Catalog) Find(f Filter) []Definition {
	var out []Definition
	for _, k := range c.keys {
		d := c.data[k].Definition
		if f.Market != "" && f.Market != k.Market || f.Region != "" && f.Region != k.Region || f.Indicator != "" && f.Indicator != k.Indicator ||
			f.Code != "" && f.Code != k.Code || f.Component != "" && f.Component != k.Component || f.Edition != "" && f.Edition != k.Edition ||
			f.Frequency != "" && f.Frequency != k.Frequency || f.Basis != "" && f.Basis != k.Basis || f.Measure != "" && f.Measure != k.Measure ||
			f.Seasonal != "" && f.Seasonal != k.Seasonal || f.Name != "" && f.Name != d.Name {
			continue
		}
		out = append(out, d)
	}
	return out
}
