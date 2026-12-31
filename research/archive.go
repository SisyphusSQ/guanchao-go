// Package research 从获准使用的索引检索个股和行业研究报告，不读取报告原件。
package research

import (
	"crypto/sha256"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Kind 区分个股研究和行业研究。
type Kind string

const (
	Stock    Kind = "stock"    // 个股报告。
	Industry Kind = "industry" // 行业报告。
)

// Catalog 指定一个渠道、一种报告及一个市场。Source 对应 content.ID.Namespace。
type Catalog struct {
	Source string
	Kind   Kind
	Market model.Market
}

func (c Catalog) valid() bool {
	return (c.Kind == Stock || c.Kind == Industry) && metadata(c.Source, c.Market, nil).Validate() == nil
}

// Party 是资料提供的机构或分析师身份。缺失字段留空，不据名字合并或推断编号。
type Party struct {
	ID   string
	Name string
}

// IndustryID 是特定分类体系、版本和市场内的行业编号，保留渠道口径。
type IndustryID struct {
	Key  sector.Key
	Code string
}

func (i IndustryID) valid(market model.Market) bool {
	return i.Key.Market == market && i.Key.Kind == sector.Industry && strings.TrimSpace(i.Key.System) != "" && strings.TrimSpace(i.Key.Version) != "" && strings.TrimSpace(i.Code) != ""
}

// Report 是一个独立来源版本的元数据。Day 是来源记录的发布日。
// Previous 只填明确的前一版。个股与行业分别使用 Stocks 或 Industries。
type Report struct {
	Origin      content.Origin
	Previous    content.ID
	Day         model.Date
	Type        string
	Title       string
	Institution Party
	Analysts    []Party
	Stocks      []model.InstrumentID
	Industries  []IndustryID
}

// Ref 在单个 Index 中定位一个报告版本，不依赖标题、分析师或评级。
type Ref struct {
	Market model.Market
	Kind   Kind
	ID     content.ID
}

// Status 描述该份目录的覆盖情况。
type Status string

const (
	Complete  Status = "complete"  // 整个窗口到 Through 已核完整。
	Partial   Status = "partial"   // 有部分记录，不保证覆盖完整。
	Truncated Status = "truncated" // 已知缺页或未达到原报总数。
	Denied    Status = "denied"    // 未获准使用该窗口。
)

// Archive 是同一目录的一个日期窗口。Total 仅填渠道提供的唯一报告版本总数。
type Archive struct {
	Catalog Catalog
	Dates   model.DateRange
	Through time.Time
	Status  Status
	Total   *int
	Rows    []Report
}

// Index 保存不可变的本地索引。目录可跨市场，各市场独立声明覆盖。
type Index struct {
	source    string
	directory *security.Directory
	archives  []Archive
	reports   map[Ref]Report
	snapshot  string
}

func metadata(source string, market model.Market, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodFile, Origin: model.OriginDerived, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: market, Dates: dates}}
}

// Read 从用户自备 JSON 数组读取获准的元数据。source 是文件标识。
// 导入个股报告时必须传入能按市场、场所、日期及截止点解析证券的目录。
func Read(source string, input io.Reader, directory *security.Directory) (*Index, error) {
	if input == nil || metadata(source, model.MarketCN, nil).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	raw, err := io.ReadAll(input)
	if err != nil {
		return nil, model.NewError(model.ErrTransport, err)
	}
	if !utf8.Valid(raw) {
		return nil, model.ErrParse
	}
	idx := &Index{source: source, directory: directory, reports: map[Ref]Report{}}
	if err := strictjson.Decode(raw, &idx.archives); err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if len(idx.archives) == 0 {
		return nil, model.ErrData
	}
	idx.snapshot = fmt.Sprintf("%x", sha256.Sum256(raw))
	for i := range idx.archives {
		if err := idx.prepare(&idx.archives[i]); err != nil {
			return nil, fmt.Errorf("archive %d: %w", i, err)
		}
	}
	if err := idx.history(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(idx.archives, func(a, b Archive) int { return strings.Compare(string(a.Dates.Start), string(b.Dates.Start)) })
	return idx, nil
}

func (idx *Index) prepare(a *Archive) error {
	if !a.Catalog.valid() || a.Dates.Validate() != nil || a.Total != nil && *a.Total < 0 {
		return model.ErrData
	}
	switch a.Status {
	case Complete:
		if a.Through.IsZero() {
			return model.ErrData
		}
	case Partial, Truncated:
	case Denied:
		if len(a.Rows) > 0 {
			return model.ErrUnauthorized
		}
		return nil
	default:
		return model.ErrData
	}
	if a.Rows == nil {
		return model.ErrData
	}
	if a.Catalog.Kind == Stock && len(a.Rows) > 0 && idx.directory == nil {
		return model.ErrInvalidRequest
	}
	local := map[content.ID]bool{}
	rows := a.Rows[:0]
	for i, r := range a.Rows {
		if err := r.validate(a); err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
		ref := Ref{Market: a.Catalog.Market, Kind: a.Catalog.Kind, ID: r.Origin.ID}
		local[ref.ID] = true
		if prev, ok := idx.reports[ref]; ok {
			if !reflect.DeepEqual(prev, r) {
				return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			continue
		}
		idx.reports[ref] = r
		rows = append(rows, r)
	}
	clear(a.Rows[len(rows):])
	a.Rows = rows
	if a.Total != nil {
		if len(local) > *a.Total {
			return model.ErrData
		}
		if len(local) < *a.Total {
			a.Status = Truncated
		}
	}
	return nil
}

func (r Report) validate(a *Archive) error {
	if r.Origin.ID.Namespace != a.Catalog.Source || !a.Dates.Contains(r.Day) {
		return model.ErrData
	}
	if err := r.Origin.Validate(); err != nil {
		return err
	}
	p := r.Origin.Published
	if p.Day != "" && p.Day != r.Day || p.At != nil && p.At.Time().Format(time.DateOnly) != string(r.Day) {
		return model.ErrData
	}
	if r.Previous != (content.ID{}) && (r.Previous.Namespace != a.Catalog.Source || r.Previous.Validate() != nil) {
		return model.ErrData
	}
	if a.Catalog.Kind == Stock {
		if len(r.Stocks) == 0 || len(r.Industries) > 0 {
			return model.ErrData
		}
		for _, s := range r.Stocks {
			if s.Validate() != nil || s.Asset != model.AssetStock || s.Market != a.Catalog.Market {
				return model.ErrData
			}
		}
	} else {
		if len(r.Industries) == 0 || len(r.Stocks) > 0 {
			return model.ErrData
		}
		for _, i := range r.Industries {
			if !i.valid(a.Catalog.Market) {
				return model.ErrData
			}
		}
	}
	return nil
}

// 引用可越过自备窗口。已知版本不允许循环引用或更正在原版发布前公开。
func (idx *Index) history() error {
	done := map[Ref]bool{}
	for ref := range idx.reports {
		var path []Ref
		for {
			if complete, seen := done[ref]; seen {
				if !complete {
					return model.ErrData
				}
				break
			}
			row := idx.reports[ref]
			done[ref] = false
			path = append(path, ref)
			ref.ID = row.Previous
			previous, ok := idx.reports[ref]
			if !ok {
				break
			}
			latest, err := model.LatestPublished([]model.VersionTimes{{Published: row.Origin.Published}, {Published: previous.Origin.Published}})
			if err == nil && latest == 1 {
				return model.ErrData
			}
		}
		for _, id := range path {
			done[id] = true
		}
	}
	return nil
}
