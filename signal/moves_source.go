package signal

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MoveField 保留源侧提供的原始量值及单位。未披露的输入不从本地复算结果填补。
type MoveField struct {
	Day   model.Date
	Name  string
	Value model.Value
}

// MoveIdentity 是同一证券、同一来源内的事件身份。不同规则或编号的同日事件分别保留。
type MoveIdentity struct {
	Rule    string
	Version string
	EventID string
}

// MoveEvent 只表示来源侧分类。Day 为原报触发日，At 只在有精确触发时刻时填入。
// Origin 的公布时间限定信息可见性，与触发时刻相互独立。
type MoveEvent struct {
	Stock  MoveStock
	ID     MoveIdentity
	Day    model.Date
	At     *model.Instant
	Window *model.DateRange
	Label  string
	Fields []MoveField
	Origin content.Origin
}

// MoveTotal 是源侧公布的同证券、同统计范围的原始汇总。
type MoveTotal struct {
	Stock  MoveStock
	Dates  model.DateRange
	Count  int
	Origin content.Origin
}

// MoveSource 每次只核对一个获准来源及一种统计口径，Namespace 须与出处一致。
type MoveSource struct {
	Namespace string
	Events    []MoveEvent
	Totals    []MoveTotal
}

// MoveSourceReport 分列可见原报、去重重算值及来源汇总。
// 缺任一方或存在时间不确定的明细时 Agrees 为空。
type MoveSourceReport struct {
	Query     MoveQuery
	Namespace string
	Details   []MoveEvent
	Count     MoveCount
	Reported  *MoveTotal
	Agrees    *bool
}

// Lookup 按触发日与信息截止点筛选，重复副本只计一次，同一事件有相互矛盾的明细时报错。
// Count 仅统计已交付的资料，不证明该渠道的市场覆盖率。
func (s MoveSource) Lookup(ctx context.Context, q MoveQuery) (MoveSourceReport, error) {
	return s.lookup(ctx, q, false)
}

// indexed 时由文件的覆盖声明判断空集，仍保留所有公开时点不确定的记录缺口。
func (s MoveSource) lookup(ctx context.Context, q MoveQuery, indexed bool) (MoveSourceReport, error) {
	if !q.valid() || strings.TrimSpace(s.Namespace) == "" {
		return MoveSourceReport{}, model.ErrInvalidRequest
	}
	out := MoveSourceReport{Query: q, Namespace: s.Namespace}
	unique := make(map[MoveIdentity]MoveEvent)
	uncertain := make(map[MoveIdentity]bool)
	for _, e := range s.Events {
		if err := ctx.Err(); err != nil {
			return MoveSourceReport{}, err
		}
		if e.Stock != q.Stock || !q.Dates.Contains(e.Day) {
			continue
		}
		if e.Origin.ID.Namespace != s.Namespace || e.Origin.Validate() != nil || e.Day.Validate() != nil ||
			strings.TrimSpace(e.ID.Rule) == "" || strings.TrimSpace(e.ID.Version) == "" || strings.TrimSpace(e.ID.EventID) == "" {
			return MoveSourceReport{}, model.ErrData
		}
		ok, err := e.Origin.VisibleAt(q.AsOf)
		if err != nil {
			uncertain[e.ID] = true
			continue
		}
		if !ok {
			continue
		}
		e, err = e.snapshot()
		if err != nil {
			return MoveSourceReport{}, err
		}
		if old, ok := unique[e.ID]; ok && !reflect.DeepEqual(old, e) {
			return MoveSourceReport{}, model.NewError(model.ErrData, model.ErrVersionConflict)
		}
		unique[e.ID] = e
	}
	unconfirmedTotal := false
	for _, t := range s.Totals {
		if err := ctx.Err(); err != nil {
			return MoveSourceReport{}, err
		}
		if t.Stock != q.Stock || t.Dates != q.Dates {
			continue
		}
		if t.Origin.ID.Namespace != s.Namespace || t.Origin.Validate() != nil || t.Count < 0 {
			return MoveSourceReport{}, model.ErrData
		}
		visible, err := t.Origin.VisibleAt(q.AsOf)
		if err != nil {
			unconfirmedTotal = true
			continue
		}
		if !visible {
			continue
		}
		if out.Reported != nil && !reflect.DeepEqual(*out.Reported, t) {
			return MoveSourceReport{}, model.NewError(model.ErrData, model.ErrVersionConflict)
		}
		t.Origin = t.Origin.Clone()
		out.Reported = &t
	}
	if unconfirmedTotal {
		out.Reported = nil
	}
	out.Count.Unknown = len(uncertain)
	for id, e := range unique {
		if !uncertain[id] {
			out.Count.Rows = append(out.Count.Rows, len(out.Details))
			out.Details = append(out.Details, e)
		}
	}
	slices.SortFunc(out.Details, func(a, b MoveEvent) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.ID.Rule, b.ID.Rule),
			cmp.Compare(a.ID.Version, b.ID.Version), cmp.Compare(a.ID.EventID, b.ID.EventID))
	})
	if !indexed && len(unique) == 0 && len(uncertain) == 0 {
		out.Count.Unknown = 1 // 未提供明细不能据此推断零次。
	}
	out.Count.finish()
	if out.Reported != nil && out.Count.Total != nil {
		agrees := out.Reported.Count == *out.Count.Total
		out.Agrees = &agrees
	}
	return out, ctx.Err()
}

// 触发不得晚于该事件的公开时间，日期级披露只验证能确定的先后关系。
func (e MoveEvent) snapshot() (MoveEvent, error) {
	dates, err := e.Origin.Published.DatesIn(moveZone)
	if err != nil || dates.End < e.Day {
		return MoveEvent{}, model.ErrData
	}
	if e.At != nil {
		day, err := model.DateAt(e.At.Time(), moveZone)
		published := e.Origin.Published.At
		if err != nil || day != e.Day || published != nil && e.At.Time().After(published.Time()) {
			return MoveEvent{}, model.ErrData
		}
		at := *e.At
		e.At = &at
	}
	if e.Window != nil {
		if e.Window.Validate() != nil || e.Window.End != e.Day {
			return MoveEvent{}, model.ErrData
		}
		w := *e.Window
		e.Window = &w
	}
	e.Origin = e.Origin.Clone()
	e.Fields = slices.Clone(e.Fields)
	for i, f := range e.Fields {
		if f.Day.Validate() != nil || f.Day > e.Day || strings.TrimSpace(f.Name) == "" || f.Value.Validate() != nil {
			return MoveEvent{}, model.ErrData
		}
		e.Fields[i].Value.Number = moveNumber(f.Value.Number)
	}
	return e, nil
}
