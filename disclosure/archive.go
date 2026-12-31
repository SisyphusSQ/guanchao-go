// Package disclosure 从用户获准使用的索引查询公告、修订及 F10 提示，不读取正文或附件。
package disclosure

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
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Kind 区分公告与资料提示。两种索引分别声明覆盖。
type Kind string

const (
	Notice Kind = "notice" // 上市公司公告。
	Hint   Kind = "hint"   // F10 公司资料提示。
)

// Event 表示本次发布的动作，后续动作保留独立版本，不覆盖原始记录。
type Event string

const (
	Original    Event = "original"    // 首次发布。
	Supplement  Event = "supplement"  // 补充。
	Correction  Event = "correction"  // 更正。
	Update      Event = "update"      // 更新。
	Replacement Event = "replacement" // 明确替代。
	Withdrawal  Event = "withdrawal"  // 撤回。
)

func (e Event) valid() bool {
	switch e {
	case Original, Supplement, Correction, Update, Replacement, Withdrawal:
		return true
	}
	return false
}

// Record 是一个渠道的独立发布版本。Issuer 为统一的发行主体标识，Day 为索引披露日。
// Canonical 只填经核实的跨源身份。Parent 指向被补充、修正、更新、替代或撤回的版本。
// 两者未知时均留零值，不能从标题或证券代码猜测。
type Record struct {
	Instrument model.InstrumentID
	Issuer     string
	Day        model.Date
	Title      string
	Category   string
	Event      Event
	Origin     content.Origin
	Canonical  content.ID
	Parent     content.ID
	// Reason 为渠道明确给出的变更原因。缺失时不从标题、动作或正文推断。
	Reason string `json:",omitempty"`
	// FirstCollected 为调用方首次取得本渠道此版本的时刻，未知时省略，不代替原始公开时间。
	FirstCollected model.Instant `json:",omitzero"`
}

func (r Record) identity() (content.ID, bool) {
	if r.Canonical != (content.ID{}) {
		return r.Canonical, true
	}
	return r.Origin.ID, false
}

// Archive 是一个渠道、场所及种类的日期窗口。Rows 按原始页汇入，重叠记录允许重复。
// Through 是能够证明完整的公开时间上界。Total 若提供，指原渠道该窗口的唯一证券关联记录数。
type Archive struct {
	Kind      Kind
	Source    string
	Venue     model.Venue
	Dates     model.DateRange
	Rows      []Record
	Complete  bool
	Through   time.Time
	Truncated bool
	Total     *int
}

// Index 绑定一份只读文件和证券目录，可并发查询。
type Index struct {
	source    string
	directory *security.Directory
	archives  []Archive
	snapshot  string
}

var venues = []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE}

func metadata(source string, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodFile, Coverage: model.Coverage{Market: model.MarketCN, Dates: dates}, Origin: model.OriginDerived, Precision: model.PrecisionDate}
}

// Read 读取单个 JSON 数组，每个元素为一个 Archive。source 是自备文件的公开标识。
// 未知字段、重复成员、同一来源身份的冲突内容均使本次读取失败。
func Read(source string, input io.Reader, directory *security.Directory) (*Index, error) {
	if metadata(source, nil).Validate() != nil || input == nil || directory == nil {
		return nil, model.ErrInvalidRequest
	}
	raw, err := io.ReadAll(input)
	if err != nil {
		return nil, model.NewError(model.ErrTransport, err)
	}
	idx := &Index{source: source, directory: directory}
	if !utf8.Valid(raw) {
		return nil, model.ErrParse
	}
	if err := strictjson.Decode(raw, &idx.archives); err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if len(idx.archives) == 0 {
		return nil, model.ErrData
	}
	idx.snapshot = fmt.Sprintf("%x", sha256.Sum256(raw))
	seen := make(map[originKey]Record)
	for i := range idx.archives {
		if err := idx.archives[i].prepare(seen); err != nil {
			return nil, fmt.Errorf("archive %d: %w", i, err)
		}
	}
	slices.SortStableFunc(idx.archives, func(a, b Archive) int { return strings.Compare(string(a.Dates.Start), string(b.Dates.Start)) })
	return idx, nil
}

// 同一原文可以关联多个证券，每个证券单独保留。一个渠道内编号和版本必须唯一。
type originKey struct {
	kind       Kind
	instrument model.InstrumentID
	id         content.ID
}

func (a *Archive) prepare(seen map[originKey]Record) error {
	if a.Kind != Notice && a.Kind != Hint || !slices.Contains(venues, a.Venue) || metadata(a.Source, &a.Dates).Validate() != nil ||
		a.Rows == nil || a.Complete && a.Through.IsZero() || a.Total != nil && *a.Total < 0 {
		return model.ErrData
	}
	local := make(map[originKey]bool)
	rows := a.Rows[:0]
	for i, r := range a.Rows {
		if err := r.validate(*a); err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
		k := originKey{a.Kind, r.Instrument, r.Origin.ID}
		local[k] = true
		if prev, ok := seen[k]; ok {
			if !reflect.DeepEqual(prev, r) {
				return fmt.Errorf("row %d: %w", i, model.NewError(model.ErrData, guanchao.ErrKeyConflict))
			}
			continue
		}
		seen[k] = r
		rows = append(rows, r)
	}
	clear(a.Rows[len(rows):])
	a.Rows = rows
	if a.Total != nil {
		if len(local) > *a.Total {
			return model.ErrData
		}
		a.Truncated = a.Truncated || len(local) < *a.Total
	}
	return nil
}

func (r Record) validate(a Archive) error {
	if r.Instrument.Validate() != nil || r.Instrument.Venue != a.Venue || r.Instrument.Asset != model.AssetStock ||
		strings.TrimSpace(r.Issuer) == "" || strings.TrimSpace(r.Title) == "" || strings.TrimSpace(r.Category) == "" ||
		!a.Dates.Contains(r.Day) || !r.Event.valid() || r.Origin.ID.Namespace != a.Source {
		return model.ErrData
	}
	if err := r.Origin.Validate(); err != nil {
		return err
	}
	if r.Canonical != (content.ID{}) && r.Canonical.Validate() != nil {
		return model.ErrData
	}
	if r.Parent != (content.ID{}) && (r.Event == Original || r.Parent.Validate() != nil || r.Parent == r.Origin.ID || r.Parent == r.Canonical) {
		return model.ErrData
	}
	return nil
}
