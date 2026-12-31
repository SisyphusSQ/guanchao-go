// Package security 按业务日期和信息截止点查询用户自有的证券目录。
package security

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ID 由名录维护方分配，在同一目录内跨更名和换码保持不变。每种证券单独分配。
type ID string

// Scope 是调用方要求核对的一组市场、场所与资产，三个维度都必须明确。
type Scope struct {
	Market model.Market
	Venue  model.Venue
	Asset  model.AssetClass
}

func (s Scope) label() string { return string(s.Venue) + "." + string(s.Asset) }

// Entry 表示一段有效期内的身份和资料。期间内任一字段变化都应拆行。
// Dates 零值继承整份快照的有效范围。名称、板块和补充资料允许缺失。
type Entry struct {
	ID         ID
	Instrument model.InstrumentID
	Dates      model.DateRange
	Board      string
	ShortName  string
	FullName   string
	Aliases    []string
	Codes      map[string]string // 来源命名空间到该来源原码，每个来源一个当期原码。
	Profile    map[string]string // 调用方提供的附加资料，字段定义由该名录说明。
}

// CodeFor 返回指定来源的原码。缺少映射时不按场所、前后缀或相似代码生成。
func (e Entry) CodeFor(provider string) (string, error) {
	if provider == "" {
		return "", model.ErrInvalidRequest
	}
	if raw := e.Codes[provider]; raw != "" {
		return raw, nil
	}
	return "", model.ErrNotCovered
}

func (e Entry) clone() Entry {
	e.Aliases = slices.Clone(e.Aliases)
	e.Codes = maps.Clone(e.Codes)
	e.Profile = maps.Clone(e.Profile)
	return e
}

// Snapshot 是一个范围在该段日期内的一版完整替换，不能提交增量。
// Published 表示本版资料对使用者公开的时间。只有确认整个范围时才能设置 Complete。
type Snapshot struct {
	Scope     Scope
	Dates     model.DateRange
	Published model.Publication
	Complete  bool
	Entries   []Entry
}

// Candidate 同时返回当期资料与本次实际选用的名录版本。
type Candidate struct {
	Entry
	Published model.Publication
}

// Directory 是只读的用户自备名录。构造后可供多个查询并发使用。
type Directory struct {
	source  string
	scopes  []Scope
	batches map[Scope][]Snapshot
}

// NewDirectory 建立带来源标识的名录。没有显式列出预期范围时，按沪深北的股票和指数核对。
// 预期范围独立于实际提交的快照，因此缺失的市场不会从核对结果消失。
func NewDirectory(source string, snapshots []Snapshot, expected ...Scope) (*Directory, error) {
	if len(expected) == 0 {
		expected = make([]Scope, 0, 6)
		for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
			for _, asset := range []model.AssetClass{model.AssetStock, model.AssetIndex} {
				expected = append(expected, Scope{Market: model.MarketCN, Venue: venue, Asset: asset})
			}
		}
	}
	d := &Directory{source: source, scopes: slices.Clone(expected), batches: make(map[Scope][]Snapshot)}
	for _, s := range expected {
		_, exists := d.batches[s]
		if exists || model.ValidateMarketVenue(s.Market, s.Venue) != nil || s.Asset.Validate() != nil || len(s.label()) > 64 {
			return nil, model.ErrInvalidRequest
		}
		d.batches[s] = nil
	}
	if err := d.meta(model.Coverage{Market: expected[0].Market}).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for i, batch := range snapshots {
		if _, ok := d.batches[batch.Scope]; !ok {
			return nil, fmt.Errorf("snapshot %d: %w", i, model.ErrUnsupported)
		}
		if err := batch.prepare(); err != nil {
			return nil, fmt.Errorf("snapshot %d: %w", i, err)
		}
		d.batches[batch.Scope] = append(d.batches[batch.Scope], batch)
	}
	return d, nil
}

func (d *Directory) meta(coverage model.Coverage) model.Provenance {
	return model.Provenance{
		Source: d.source, Method: model.MethodCustom, Coverage: coverage,
		Precision: model.PrecisionDate, Origin: model.OriginRaw,
	}
}

func clonePublication(p model.Publication) model.Publication {
	if p.At != nil {
		t := *p.At
		p.At = &t
	}
	return p
}

// 同一版内，同一个身份和同一个规范标识都不能同时映射到两行。
// 不同证券的裸码、名称或来源原码可以相同，留给查询时消歧。
func (s *Snapshot) prepare() error {
	if err := s.Dates.Validate(); err != nil {
		return model.NewError(model.ErrData, err)
	}
	s.Published = clonePublication(s.Published)
	s.Entries = slices.Clone(s.Entries)
	for i, e := range s.Entries {
		if e.Dates == (model.DateRange{}) {
			e.Dates = s.Dates
		}
		if err := e.validate(*s); err != nil {
			return fmt.Errorf("entry %d: %w", i, err)
		}
		s.Entries[i] = e.clone()
	}
	slices.SortStableFunc(s.Entries, func(a, b Entry) int {
		return strings.Compare(string(a.Dates.Start), string(b.Dates.Start))
	})
	byID := make(map[ID]model.Date)
	byCode := make(map[model.InstrumentID]model.Date)
	for _, e := range s.Entries {
		if byID[e.ID] >= e.Dates.Start || byCode[e.Instrument] >= e.Dates.Start {
			return model.NewError(model.ErrData, model.ErrVersionConflict)
		}
		byID[e.ID], byCode[e.Instrument] = e.Dates.End, e.Dates.End
	}
	return nil
}

func (e Entry) validate(s Snapshot) error {
	id := e.Instrument
	if err := id.Validate(); err != nil {
		return model.NewError(model.ErrData, err)
	}
	if strings.TrimSpace(string(e.ID)) == "" || id.Market != s.Scope.Market || id.Venue != s.Scope.Venue ||
		id.Asset != s.Scope.Asset || e.Dates.Validate() != nil || !s.Dates.Contains(e.Dates.Start) || !s.Dates.Contains(e.Dates.End) {
		return model.ErrData
	}
	for source, raw := range e.Codes {
		id.Code = raw
		if strings.TrimSpace(source) == "" || id.Validate() != nil {
			return model.ErrData
		}
	}
	return nil
}

// 对每个范围单独挑选覆盖该日、且在截止点已经公开的最新整版名录。
func (d *Directory) selectSnapshot(s Scope, day model.Date, asOf time.Time) (*Snapshot, *model.QueryError) {
	var relevant []*Snapshot
	var times []model.VersionTimes
	for i := range d.batches[s] {
		b := &d.batches[s][i]
		if b.Dates.Contains(day) {
			relevant = append(relevant, b)
			times = append(times, model.VersionTimes{Published: b.Published})
		}
	}
	i, err := model.LatestKnown(times, asOf)
	if err != nil {
		kind := model.ErrData
		if errors.Is(err, model.ErrTimeUncertain) {
			kind = model.ErrNotCovered
		}
		return nil, model.NewError(kind, err)
	}
	if i < 0 {
		return nil, nil
	}
	return relevant[i], nil
}
