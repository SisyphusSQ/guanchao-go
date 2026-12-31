// Package news 读取用户自备的个股新闻、财经快讯、政策及节目目录元数据。
// 不访问原站、下载正文、复制节目或搭建推送服务。
package news

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// Kind 表示独立核对的目录种类。
type Kind string

const (
	Stock   Kind = "stock"   // 个股新闻。
	Flash   Kind = "flash"   // 财经快讯。
	Program Kind = "program" // 节目目录。
)

// Feed 精确区分渠道、栏目和语言。不同语言的同一事项不能共用消费进度。
type Feed struct {
	Kind     Kind
	Source   string
	Channel  string
	Language string
}

func (f Feed) valid() bool {
	return (f.Kind == Stock || f.Kind == Flash || f.Kind == Program || f.Kind == Policy) && metadata(f.Source, f.Kind, nil).Validate() == nil &&
		strings.TrimSpace(f.Channel) != "" && strings.TrimSpace(f.Language) != ""
}

// Action 区分原始发布与后续独立版本。
type Action string

const (
	Release    Action = "release"    // 首发。
	Update     Action = "update"     // 更新。
	Correction Action = "correction" // 更正。
	Withdrawal Action = "withdrawal" // 撤回。
)

// Link 记录渠道确认的关联证券及代码生效日。多只股票分别关联，不从标题提取。
type Link struct {
	Instrument model.InstrumentID
	Day        model.Date
}

// Entry 只含允许展示的索引字段。Origin.Published 是当前版本的公开时间。
// 修订版用 Previous 指向上版，FirstPublished 可另记原文首发时间。
// BackfilledAt 是来源确认的补入此索引的时刻，不能用本机采集时间替代。
type Entry struct {
	Origin         content.Origin
	Title          string
	Action         Action
	Previous       content.ID
	FirstPublished model.Publication
	BackfilledAt   *model.Instant
	Links          []Link
	BroadcastDay   model.Date  `json:",omitempty"`
	Regulation     *Regulation `json:",omitempty"`
}

// Status 表示原始目录窗口的取得情况。
type Status string

const (
	Complete    Status = "complete"    // 明确完整。
	Denied      Status = "denied"      // 未获准读取，无条目。
	Interrupted Status = "interrupted" // 读取中断，可能已有部分条目。
	Truncated   Status = "truncated"   // 已知有缺页或条目总数不足。
	Partial     Status = "partial"     // 仅有部分记录，完整性待核。
)

// Archive 是一个 Feed 在版本公开时间左闭右开区间内的元数据。
// Through 限定可确认的截止点，Total 为原报唯一版本数，Rows 可包含相邻页重叠。
type Archive struct {
	Feed    Feed
	Times   model.TimeRange
	Through time.Time
	Status  Status
	Total   *int
	Rows    []Entry
}

// shortfall 按本窗口的唯一版本数判断，不能用跨窗口去重后的行数推算。
type indexedArchive struct {
	Archive
	shortfall bool
}

// Index 是只读的内存索引。只有带证券关联的目录才需要证券目录。
type Index struct {
	source    string
	directory *security.Directory
	archives  []indexedArchive
	snapshot  string
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Read 只接收单个 Archive 数组。正文、文字稿等未声明字段或重复成员均拒绝读取。
func Read(source string, input io.Reader, directory *security.Directory) (*Index, error) {
	if input == nil || metadata(source, Stock, nil).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	raw, err := io.ReadAll(input)
	if err != nil {
		return nil, model.NewError(model.ErrTransport, err)
	}
	if !utf8.Valid(raw) {
		return nil, model.ErrParse
	}
	idx := &Index{source: source, directory: directory}
	if err := strictjson.Decode(raw, &idx.archives); err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if len(idx.archives) == 0 {
		return nil, model.ErrData
	}
	idx.snapshot = digest(raw)
	seen := make(map[Feed]map[content.ID]Entry)
	for i := range idx.archives {
		a := &idx.archives[i]
		if seen[a.Feed] == nil {
			seen[a.Feed] = make(map[content.ID]Entry)
		}
		if err := a.prepare(seen[a.Feed], directory); err != nil {
			return nil, fmt.Errorf("archive %d: %w", i, err)
		}
	}
	for _, versions := range seen {
		if err := validateHistory(versions); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(idx.archives, func(a, b indexedArchive) int { return a.Times.Start.Compare(b.Times.Start) })
	return idx, nil
}

func (a *indexedArchive) prepare(seen map[content.ID]Entry, directory *security.Directory) error {
	if !a.Feed.valid() || a.Times.Validate() != nil || a.Times.Start.Equal(a.Times.End) || a.Total != nil && *a.Total < 0 {
		return model.ErrData
	}
	switch a.Status {
	case Complete:
		if a.Through.IsZero() {
			return model.ErrData
		}
	case Denied:
		if len(a.Rows) > 0 {
			return model.ErrUnauthorized
		}
		return nil
	case Interrupted, Truncated, Partial:
	default:
		return model.ErrData
	}
	if a.Rows == nil {
		return model.ErrData
	}
	distinct := make(map[content.ID]bool)
	rows := a.Rows[:0]
	for i, r := range a.Rows {
		if len(r.Links) > 0 && directory == nil {
			return model.ErrInvalidRequest
		}
		if err := r.validate(&a.Archive); err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
		id := r.Origin.ID
		repeated := distinct[id]
		distinct[id] = true
		if prev, ok := seen[id]; ok {
			if !reflect.DeepEqual(prev, r) {
				return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			// 已知发布时间的重复行必落在两窗口交集内。未知时间要在各个窗口保留缺口。
			if !repeated && r.Origin.Published == (model.Publication{}) {
				rows = append(rows, r)
			}
			continue
		}
		seen[id] = r
		rows = append(rows, r)
	}
	clear(a.Rows[len(rows):])
	a.Rows = rows
	if a.Total != nil {
		if len(distinct) > *a.Total {
			return model.ErrData
		}
		a.shortfall = len(distinct) < *a.Total
	}
	return nil
}

func (r Entry) validate(a *Archive) error {
	if r.Origin.ID.Namespace != a.Feed.Source || (a.Feed.Kind == Program) != (r.BroadcastDay != "") ||
		a.Feed.Kind == Stock && len(r.Links) == 0 {
		return model.ErrData
	}
	if (a.Feed.Kind == Policy) != (r.Regulation != nil) {
		return model.ErrData
	}
	if r.Regulation != nil && !r.Regulation.valid(r.Previous) {
		return model.ErrData
	}
	if err := r.Origin.Validate(); err != nil {
		return err
	}
	switch r.Action {
	case Release:
		if r.Previous != (content.ID{}) || r.FirstPublished != (model.Publication{}) {
			return model.ErrData
		}
	case Update, Correction, Withdrawal:
		if r.Previous.Validate() != nil || r.Previous.Namespace != a.Feed.Source || r.Previous == r.Origin.ID {
			return model.ErrData
		}
		if p := r.FirstPublished; p != (model.Publication{}) {
			if _, err := model.LatestPublished([]model.VersionTimes{{Published: p}}); err != nil {
				return model.NewError(model.ErrData, err)
			}
			if earlier(r.Origin.Published, p) {
				return model.ErrData
			}
		}
	default:
		return model.ErrData
	}
	if r.BackfilledAt != nil && earlier(model.Publication{At: r.BackfilledAt}, r.Origin.Published) {
		return model.ErrData
	}
	if w, ok := window(r.Origin.Published); ok && (w.Start.Before(a.Times.Start) || w.End.After(a.Times.End)) {
		return model.ErrData
	}
	for _, link := range r.Links {
		id := link.Instrument
		if id.Validate() != nil || id.Asset != model.AssetStock || link.Day == "" ||
			id.Venue != model.VenueXSHG && id.Venue != model.VenueXSHE && id.Venue != model.VenueBJSE {
			return model.ErrData
		}
	}
	return nil
}

func earlier(first, second model.Publication) bool {
	i, err := model.LatestPublished([]model.VersionTimes{{Published: first}, {Published: second}})
	return err == nil && i == 1
}

// window 只计算筛选边界，不给日期级来源补造时刻。输入已由 content.Origin.Validate 校验。
func window(p model.Publication) (model.TimeRange, bool) {
	if p.At != nil {
		t := p.At.Time()
		return model.TimeRange{Start: t, End: t.Add(time.Nanosecond)}, true
	}
	if p.Day == "" {
		return model.TimeRange{}, false
	}
	location, _ := time.LoadLocation(p.Zone)
	start, _ := time.ParseInLocation(time.DateOnly, string(p.Day), location)
	y, m, d := start.Date()
	return model.TimeRange{Start: start, End: time.Date(y, m, d+1, 0, 0, 0, 0, location)}, true
}

func entryKey(f Feed, id content.ID) string {
	data, _ := json.Marshal([]any{f, id})
	return string(data)
}

// 允许父版本位于文件覆盖范围外。已收录的引用链不能循环或把更正排在原版之前。
func validateHistory(rows map[content.ID]Entry) error {
	done := make(map[content.ID]bool)
	for id := range rows {
		var path []content.ID
		for {
			if complete, ok := done[id]; ok {
				if !complete {
					return model.ErrData
				}
				break
			}
			row := rows[id]
			done[id] = false
			path = append(path, id)
			parent, ok := rows[row.Previous]
			if !ok {
				break
			}
			if earlier(row.Origin.Published, parent.Origin.Published) {
				return model.ErrData
			}
			id = row.Previous
		}
		for _, key := range path {
			done[key] = true
		}
	}
	return nil
}
