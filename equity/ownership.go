package equity

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Notice 在同一方案或合同内用 RecordID 标识一个事实。
// 不同进度、交易或操作使用不同 RecordID，只有同一事实的修订才使用 Replaces。
// Start 是已披露的本次区间起点，Cutoff 是实际交易日或统计截止日。
type Notice struct {
	Disclosure
	RecordID string
	// Withdrawn 只标记明确撤回同一记录的上版，撤回版本不携带新的执行量。
	Withdrawn bool `json:",omitempty"`
	// Collected 保存本版首次取得时刻，未知时留空，不代替 Published。
	Collected model.Instant `json:",omitzero"`
	Start     model.Date    `json:",omitempty"`
	Cutoff    model.Date    `json:",omitempty"`
}

// Holder 仅保存来源明示的主体。ID 为空时不使用名称或股数猜测身份。
type Holder struct {
	ID   string `json:",omitempty"`
	Name string `json:",omitempty"`
}

// OwnershipView 选择公告时间轴或实际业务时间轴。
type OwnershipView string

const (
	PlanNotices   OwnershipView = "plans"      // 按公告日看计划条款，含延期、终止。
	Executions    OwnershipView = "executions" // 按交易、截止或统计日期看有效事实。
	NoticeHistory OwnershipView = "history"    // 按公告日看全部可见版本，不作跨行计算。
)

// OwnershipQuery 按完整证券身份和信息截止时刻选版，Dates 为所选时间轴上的闭区间。
// PlanID 和 HolderID 可选。HolderID 只用于增减持和质押，按公开标识精确匹配。
type OwnershipQuery struct {
	ID       model.InstrumentID
	PlanID   string
	HolderID string
	Dates    model.DateRange
	AsOf     time.Time
	View     OwnershipView
}

// OwnershipData 分别提供自有的方案、交易和质押披露。三类至少提供一类。
type OwnershipData struct {
	Buybacks []Buyback
	Holdings []HoldingChange
	Pledges  []Pledge
}

type noticeKey struct{ plan, record string }

type notices[T any] map[model.InstrumentID]map[noticeKey][]T

// OwnershipBook 是可并发查询的本地披露集。构造和返回时均复制原始证据。
type OwnershipBook struct {
	source   string
	buybacks notices[Buyback]
	holdings notices[HoldingChange]
	pledges  notices[Pledge]
}

func (n Notice) notice() Notice { return n }

func (n Notice) failure(err error) *PlanError {
	return &PlanError{PlanID: n.PlanID, RecordID: n.RecordID, Version: n.Version, cause: err}
}

func (n Notice) validate() error {
	if err := n.Disclosure.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(n.RecordID) == "" || n.Withdrawn && n.Replaces == "" {
		return model.ErrInvalidRequest
	}
	if n.Cutoff != "" && n.Cutoff.Validate() != nil ||
		n.Start != "" && (n.Start.Validate() != nil || n.Start > n.Cutoff) {
		return model.ErrInvalidTime
	}
	return nil
}

// 查询公告按确切时刻的上海日期或来源给出的自然日。实际数不得早于统计截止日公开。
func (n Notice) day(view OwnershipView) (model.Date, error) {
	day := n.Published.Day
	if n.Published.At != nil {
		var err error
		day, err = model.DateAt(n.Published.At.Time(), "Asia/Shanghai")
		if err != nil {
			return "", err
		}
	}
	if view != Executions {
		return day, nil
	}
	if n.Cutoff == "" {
		return "", ErrMissingDate
	}
	if n.Published.At != nil || n.Published.Zone == "Asia/Shanghai" {
		if day < n.Cutoff {
			return "", model.ErrInvalidTime
		}
		return n.Cutoff, nil
	}
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return "", err
	}
	start, err := time.ParseInLocation(time.DateOnly, string(n.Cutoff), zone)
	if err != nil {
		return "", err
	}
	before, err := n.Published.VisibleAt(start.Add(-time.Nanosecond))
	if err != nil {
		return "", err
	}
	if before {
		return "", model.ErrInvalidTime
	}
	return n.Cutoff, nil
}

type ownershipEntry[T any] interface {
	disclosure() Disclosure
	notice() Notice
	holderID() string
	planned() bool
	validate() error
	clone() T
	withCollected(model.Instant) T
}

func indexNotices[T ownershipEntry[T]](index notices[T], rows []T) error {
	for _, row := range rows {
		if err := row.validate(); err != nil {
			return model.NewError(model.ErrInvalidRequest, err)
		}
		n := row.notice()
		if index[n.ID] == nil {
			index[n.ID] = make(map[noticeKey][]T)
		}
		key := noticeKey{n.PlanID, n.RecordID}
		versions := index[n.ID][key]
		i := slices.IndexFunc(versions, func(existing T) bool {
			return existing.notice().Version == n.Version && reflect.DeepEqual(existing.withCollected(n.Collected), row)
		})
		if i >= 0 {
			prev := versions[i].notice().Collected
			if n.Collected.String() != "" && (prev.String() == "" || n.Collected.Time().Before(prev.Time())) {
				versions[i] = versions[i].withCollected(n.Collected)
			}
			continue
		}
		index[n.ID][key] = append(versions, row.clone())
	}
	return nil
}

// NewOwnershipBook 按方案、独立记录和版本建索引，不按展示名称或数值相似度去重。
func NewOwnershipBook(source string, data OwnershipData) (*OwnershipBook, error) {
	if len(data.Buybacks)+len(data.Holdings)+len(data.Pledges) == 0 {
		return nil, model.ErrInvalidRequest
	}
	if err := provenance(source, model.InstrumentID{Market: model.MarketCN}, nil).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	b := &OwnershipBook{source: source, buybacks: make(notices[Buyback]), holdings: make(notices[HoldingChange]), pledges: make(notices[Pledge])}
	if err := indexNotices(b.buybacks, data.Buybacks); err != nil {
		return nil, err
	}
	if err := indexNotices(b.holdings, data.Holdings); err != nil {
		return nil, err
	}
	if err := indexNotices(b.pledges, data.Pledges); err != nil {
		return nil, err
	}
	return b, nil
}

// breaks 只为需要跨期差分的披露记录断点。计划变更按公告日，
// 撤回执行记录按被撤回的统计截止日。空日表示版本未能确定，不能选取比较基准。
type breaks[T any] struct {
	matches func(T) bool
	days    map[string][]model.Date
}

// 先按可知时间选版，再按业务日期过滤。区间左侧的已知事实仅供复算基数或核对合同。
func selectNotices[T ownershipEntry[T], R any](ctx context.Context, source string, index notices[T], q OwnershipQuery, out *model.Result[R], cuts *breaks[T]) ([]T, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := q.describeOwnership(); err != nil {
		return nil, err
	}
	out.Meta = provenance(source, q.ID, &q.Dates)
	byKey := index[q.ID]
	var keys []noticeKey
	for key := range byKey {
		if q.PlanID == "" || key.plan == q.PlanID {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		out.Completeness = model.NotCovered
		return nil, out.Err()
	}
	slices.SortFunc(keys, func(a, b noticeKey) int { return cmp.Or(cmp.Compare(a.plan, b.plan), cmp.Compare(a.record, b.record)) })
	type dated struct {
		day model.Date
		row T
	}
	var selected []dated
	matches := func(row T) bool {
		return (q.HolderID == "" || row.holderID() == q.HolderID) &&
			(q.View == NoticeHistory || row.planned() == (q.View == PlanNotices))
	}
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(byKey[key], matches) && (cuts == nil || !slices.ContainsFunc(byKey[key], cuts.matches)) {
			continue
		}
		rows, err := known(byKey[key], q.AsOf)
		if err != nil {
			reportFailure(out, q.ID, &PlanError{PlanID: key.plan, RecordID: key.record, cause: err})
			if cuts != nil {
				cuts.days[key.plan] = append(cuts.days[key.plan], "")
			}
			continue
		}
		if cuts != nil {
			for i, v := range rows {
				if !cuts.matches(v) {
					continue
				}
				n := v.notice()
				if n.Withdrawn && i != len(rows)-1 {
					continue
				}
				day, err := n.day(NoticeHistory)
				if err != nil {
					return nil, err
				}
				if n.Withdrawn && i > 0 && rows[i-1].notice().Cutoff != "" {
					day = rows[i-1].notice().Cutoff
				}
				cuts.days[key.plan] = append(cuts.days[key.plan], day)
			}
		}
		if q.View != NoticeHistory && len(rows) > 0 {
			rows = rows[len(rows)-1:]
		}
		for i, row := range rows {
			n := row.notice()
			if n.Withdrawn && q.View != NoticeHistory {
				continue
			}
			// 撤回版本可能不再列股东。仅按同一记录中明确替代的直接前版匹配，
			// 不给撤回行补造主体，也不靠同名主体串联其他披露。
			byPrevious := q.View == NoticeHistory && n.Withdrawn && row.holderID() == "" && i > 0 && matches(rows[i-1])
			if !matches(row) && !byPrevious {
				continue
			}
			day, err := n.day(q.View)
			if err != nil {
				reportFailure(out, q.ID, n.failure(err))
				if cuts != nil {
					cuts.days[n.PlanID] = append(cuts.days[n.PlanID], "")
				}
				continue
			}
			if day > q.Dates.End || q.View != Executions && day < q.Dates.Start {
				continue
			}
			selected = append(selected, dated{day, row})
		}
	}
	// 同日独立事实仅按标识稳定展示，不由标识推断交易先后。
	slices.SortStableFunc(selected, func(a, b dated) int { return cmp.Compare(a.day, b.day) })
	result := make([]T, len(selected))
	for i, item := range selected {
		result[i] = item.row.clone()
		if item.row.notice().Collected.Time().After(q.AsOf) {
			result[i] = result[i].withCollected(model.Instant{})
		}
	}
	return result, nil
}

func appendOwnership[T any](out *model.Result[T], row T, derived bool) {
	r := model.Record[T]{Value: row}
	if derived {
		meta := out.Meta
		meta.Origin = model.OriginDerived
		r.Meta = &meta
	}
	out.Records = append(out.Records, r)
}
