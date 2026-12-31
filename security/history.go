package security

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Listing 是交易场所内的上市阶段，不表示个股在某一时刻一定可以成交。
type Listing string

const (
	BeforeListing    Listing = "before_listing"    // 已证实尚未上市。
	Listed           Listing = "listed"            // 已上市，含有明确依据的恢复上市。
	ListingSuspended Listing = "listing_suspended" // 暂停上市，与临时停牌分开。
	DelistingPeriod  Listing = "delisting_period"  // 退市整理期。
	TradingEnded     Listing = "trading_ended"     // 交易已结束，尚待摘牌。
	Delisted         Listing = "delisted"          // 已终止上市。
)

// Risk 表示已经证实的警示类别。没有资料不等于 NoWarning。
type Risk string

const (
	NoWarning        Risk = "none"      // 确认没有风险警示。
	OtherWarning     Risk = "other"     // 其他风险警示。
	DelistingWarning Risk = "delisting" // 退市风险警示。
	BothWarnings     Risk = "both"      // 退市风险警示和其他风险警示并存。
)

// ErrHistoryConflict 表示同一维度的有效记录重叠，或同一事件的版本证据冲突。
var ErrHistoryConflict = errors.New("conflicting security history")

// Period 是同一业务事实的一个版本。Dates 为已确认的有效日期闭区间。
// Key 在同一证券、同一维度内标识一个事件，更正时保留 Key 与首次 Published。
// Planned 可保留原计划日。仅有计划时不能据此构造已生效的记录。
type Period[T comparable] struct {
	Key       string
	Value     T
	Dates     model.DateRange
	Published model.Publication
	Revised   *model.Publication `json:",omitempty"`
	Planned   model.Date         `json:",omitempty"`
	Reference string             `json:",omitempty"` // 可公开的公告编号或版本标识。
}

func (p Period[T]) clone() Period[T] {
	p.Published = clonePublication(p.Published)
	if p.Revised != nil {
		r := clonePublication(*p.Revised)
		p.Revised = &r
	}
	return p
}

// Timeline 以名录稳定键关联四种独立状态。同日发生的多种变更分别填写。
// 已经摘牌的证券仍保留其原场所的历史，不依赖当前目录是否收录。
type Timeline struct {
	Scope      Scope
	ID         ID
	Listings   []Period[Listing]
	ShortNames []Period[string]
	FullNames  []Period[string]
	Risks      []Period[Risk]
}

// HistoryQuery 指定稳定身份、业务日和信息截止时刻。
type HistoryQuery struct {
	Scope Scope
	ID    ID
	Day   model.Date
	AsOf  time.Time
}

// State 只包含所查维度中可确认的记录，未知或未请求的维度为 nil。
type State struct {
	Scope     Scope
	ID        ID
	Day       model.Date
	Listing   *Period[Listing] `json:",omitempty"`
	ShortName *Period[string]  `json:",omitempty"`
	FullName  *Period[string]  `json:",omitempty"`
	Risk      *Period[Risk]    `json:",omitempty"`
}

// History 是用户自有历史资料的只读副本，可并发查询。
type History struct {
	source string
	data   map[Scope]map[ID]*historyRows
}

type historyRows struct {
	listings   series[Listing]
	shortNames series[string]
	fullNames  series[string]
	risks      series[Risk]
}

// NewHistory 建立时点历史。每个范围内的证券只提交一条 Timeline，所有版本放在一起。
// 有效区间反向或类别非法会拒绝输入。跨版本、跨事件的冲突在查询时按截止点判断。
func NewHistory(source string, timelines []Timeline) (*History, error) {
	if len(timelines) == 0 {
		return nil, model.ErrInvalidRequest
	}
	h := &History{source: source, data: make(map[Scope]map[ID]*historyRows)}
	if err := h.meta(model.Coverage{Market: timelines[0].Scope.Market}).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for i, t := range timelines {
		if err := h.add(t); err != nil {
			return nil, fmt.Errorf("timeline %d: %w", i, err)
		}
	}
	return h, nil
}

func (h *History) add(t Timeline) error {
	s := t.Scope
	if model.ValidateMarketVenue(s.Market, s.Venue) != nil || s.Asset.Validate() != nil || strings.TrimSpace(string(t.ID)) == "" {
		return model.ErrInvalidRequest
	}
	if h.data[s] == nil {
		h.data[s] = make(map[ID]*historyRows)
	}
	if h.data[s][t.ID] != nil {
		return model.NewError(model.ErrData, ErrHistoryConflict)
	}
	r := new(historyRows)
	nonempty := func(name string, _ model.DateRange) bool { return strings.TrimSpace(name) != "" }
	if err := r.listings.add(t.Listings, func(v Listing, _ model.DateRange) bool {
		return v == BeforeListing || v == Listed || v == ListingSuspended || v == DelistingPeriod || v == TradingEnded || v == Delisted
	}); err != nil {
		return fmt.Errorf("listing: %w", err)
	}
	if err := r.shortNames.add(t.ShortNames, nonempty); err != nil {
		return fmt.Errorf("short name: %w", err)
	}
	if err := r.fullNames.add(t.FullNames, nonempty); err != nil {
		return fmt.Errorf("full name: %w", err)
	}
	if err := r.risks.add(t.Risks, func(v Risk, _ model.DateRange) bool {
		return v == NoWarning || v == OtherWarning || v == DelistingWarning || v == BothWarnings
	}); err != nil {
		return fmt.Errorf("risk: %w", err)
	}
	h.data[s][t.ID] = r
	return nil
}

// 一个维度内按事件键分组，保留不同事件的独立性。区间变动不影响修订链归属。
type series[T comparable] [][]Period[T]

func (s *series[T]) add(rows []Period[T], valid func(T, model.DateRange) bool) error {
	index := make(map[string]int)
	for i, p := range rows {
		if strings.TrimSpace(p.Key) == "" || !valid(p.Value, p.Dates) || p.Dates.Validate() != nil || p.Planned != "" && p.Planned.Validate() != nil {
			return fmt.Errorf("period %d: %w", i, model.ErrData)
		}
		n, ok := index[p.Key]
		if !ok {
			n = len(*s)
			index[p.Key] = n
			*s = append(*s, nil)
		}
		group := (*s)[n]
		if !slices.ContainsFunc(group, func(old Period[T]) bool { return reflect.DeepEqual(old, p) }) {
			(*s)[n] = append(group, p.clone())
		}
	}
	return nil
}

func (s series[T]) at(day model.Date, asOf time.Time) (*Period[T], error) {
	var hit *Period[T]
	for _, versions := range s {
		// 若没有任一版涉及该日，相应事件的披露精度不影响本次查询。
		if !slices.ContainsFunc(versions, func(p Period[T]) bool { return p.Dates.Contains(day) }) {
			continue
		}
		selected, err := latestPeriod(versions, asOf)
		if err != nil {
			return nil, err
		}
		if selected == nil {
			continue
		}
		// 修订可能移走原版的起止日，不能先丢弃不含该日的版本。
		if !selected.Dates.Contains(day) {
			continue
		}
		if hit != nil {
			return nil, ErrHistoryConflict
		}
		hit = selected
	}
	if hit == nil {
		return nil, model.ErrNotCovered
	}
	return hit, nil
}

// latestPeriod 在一项事件的修订链中选版。不同首次公告不能靠重用键相互覆盖。
func latestPeriod[T comparable](versions []Period[T], asOf time.Time) (*Period[T], error) {
	times := make([]model.VersionTimes, len(versions))
	for i, p := range versions {
		times[i] = model.VersionTimes{Effective: p.Dates.Start, Published: p.Published, Revised: p.Revised}
	}
	n, err := model.LatestKnown(times, asOf)
	if errors.Is(err, model.ErrVersionConflict) {
		return nil, errors.Join(ErrHistoryConflict, err)
	}
	if err != nil {
		return nil, err
	}
	if n < 0 {
		return nil, nil
	}
	selected := versions[n]
	for i, p := range versions {
		if i != n && !p.Published.SameEvidence(selected.Published) {
			visible, err := times[i].VisibleAt(asOf)
			if err != nil {
				return nil, err
			}
			if visible {
				return nil, ErrHistoryConflict
			}
		}
	}
	p := selected.clone()
	return &p, nil
}
