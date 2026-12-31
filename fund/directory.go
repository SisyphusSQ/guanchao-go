package fund

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Entry 将同一版产品与所属份额关联，产品信息变动时拆成不重叠的行。
type Entry struct {
	Product Product
	Shares  []Share
}

// Snapshot 是一个市场在声明日期范围内的一版资料。新版完整替换该范围，不叠加旧版。
// 只有核实市场范围、标识和份额均完整时才可设置 Complete。
type Snapshot struct {
	Market    model.Market
	Dates     model.DateRange
	Published model.Publication
	Complete  bool
	Entries   []Entry
}

// Directory 保存按市场分版的只读基金目录，可并发查询。
type Directory struct {
	source string
	data   map[model.Market][]Snapshot
}

// NewDirectory 从调用方有权使用的资料建立基金目录。相同名称和代码不会自动合并。
func NewDirectory(source string, snapshots []Snapshot) (*Directory, error) {
	if len(snapshots) == 0 {
		return nil, model.ErrInvalidRequest
	}
	d := &Directory{source: source, data: make(map[model.Market][]Snapshot)}
	if err := d.meta(snapshots[0].Market, snapshots[0].Dates).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for i, b := range snapshots {
		if err := b.prepare(); err != nil {
			return nil, fmt.Errorf("snapshot %d: %w", i, err)
		}
		d.data[b.Market] = append(d.data[b.Market], b)
	}
	return d, nil
}

func (d *Directory) meta(m model.Market, dates model.DateRange) model.Provenance {
	return model.Provenance{Source: d.source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: m, Dates: &dates}}
}

func clonePublication(p model.Publication) model.Publication {
	if p.At != nil {
		at := *p.At
		p.At = &at
	}
	return p
}

func (b *Snapshot) prepare() error {
	if (model.Coverage{Market: b.Market, Dates: &b.Dates}).Validate() != nil {
		return model.ErrData
	}
	b.Published = clonePublication(b.Published)
	b.Entries = slices.Clone(b.Entries)
	// 同版允许同一产品或份额在不相交的日期变更名称、类别或渠道。
	type identity struct {
		product ProductID
		share   ShareID
	}
	periods := make(map[identity][]model.DateRange)
	for i, e := range b.Entries {
		p := e.Product.clone()
		if p.Dates == (model.DateRange{}) {
			p.Dates = b.Dates
		}
		if strings.TrimSpace(string(p.ID)) == "" || !validRow(b.Dates, p.Dates, p.Life, p.Aliases) || slices.ContainsFunc(p.Categories, func(c Category) bool { return strings.TrimSpace(string(c)) == "" }) {
			return fmt.Errorf("product %d: %w", i, model.ErrData)
		}
		k := identity{product: p.ID}
		periods[k] = append(periods[k], p.Dates)
		e.Product = p
		e.Shares = slices.Clone(e.Shares)
		for j, s := range e.Shares {
			if s.Dates == (model.DateRange{}) {
				s.Dates = p.Dates
			}
			if strings.TrimSpace(string(s.ID)) == "" || s.Class != "" && strings.TrimSpace(s.Class) == "" ||
				s.Currency != "" && s.Currency.Validate() != nil || !validRow(p.Dates, s.Dates, s.Life, s.Aliases) {
				return fmt.Errorf("product %d share %d: %w", i, j, model.ErrData)
			}
			for _, r := range s.Routes {
				if !r.valid(b.Market) {
					return fmt.Errorf("product %d share %d route: %w", i, j, model.ErrData)
				}
			}
			k.share = s.ID
			periods[k] = append(periods[k], s.Dates)
			e.Shares[j] = s.clone()
		}
		b.Entries[i] = e
	}
	for _, ranges := range periods {
		slices.SortFunc(ranges, func(a, b model.DateRange) int { return cmp.Compare(a.Start, b.Start) })
		for i := 1; i < len(ranges); i++ {
			if ranges[i].Start <= ranges[i-1].End {
				return model.NewError(model.ErrData, model.ErrVersionConflict)
			}
		}
	}
	return nil
}

func validRow(parent, dates model.DateRange, life Lifecycle, aliases []Alias) bool {
	if dates.Validate() != nil || !parent.Contains(dates.Start) || !parent.Contains(dates.End) {
		return false
	}
	for _, a := range aliases {
		if strings.TrimSpace(a.Source) == "" || strings.TrimSpace(a.Value) == "" {
			return false
		}
	}
	for _, d := range []model.Date{life.Issued, life.Established, life.Terminated} {
		if d != "" && d.Validate() != nil {
			return false
		}
	}
	if life.Terminated != "" && (life.Established > life.Terminated || life.Issued > life.Terminated) {
		return false
	}
	if change := life.Change; change != nil {
		if change.Day.Validate() != nil || change.Day > dates.Start {
			return false
		}
		switch change.Kind {
		case Transformed, Merged, ShareChanged, Liquidated:
		default:
			return false
		}
		for _, v := range change.From {
			if strings.TrimSpace(string(v.Product)) == "" {
				return false
			}
		}
	}
	return true
}

func (r Route) valid(m model.Market) bool {
	switch r.Channel {
	case Exchange:
		return (model.InstrumentID{Market: m, Venue: r.Venue, Code: r.Code, Asset: model.AssetFund}).Validate() == nil
	case OffExchange:
		return r.Venue == "" && strings.TrimSpace(r.Code) != ""
	default:
		return false
	}
}

func (d *Directory) selectSnapshot(m model.Market, day model.Date, asOf time.Time) (*Snapshot, error) {
	batches := d.data[m]
	if len(batches) == 0 {
		return nil, model.ErrUnsupported
	}
	var relevant []*Snapshot
	var times []model.VersionTimes
	for i := range batches {
		b := &batches[i]
		if b.Dates.Contains(day) {
			relevant = append(relevant, b)
			times = append(times, model.VersionTimes{Published: b.Published})
		}
	}
	i, err := model.LatestKnown(times, asOf)
	if err != nil || i < 0 {
		return nil, err
	}
	return relevant[i], nil
}
