package signal

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// WatchKind 分开查询重点监控和风险名单。上市状态中的风险警示不能自动生成名单项。
type WatchKind string

const (
	WatchPriority WatchKind = "priority" // 正式披露的重点监控。
	WatchRisk     WatchKind = "risk"     // 正式披露的风险名单。
)

// WatchRelease 只解除所关联的一项。Effective 是解除或撤销生效的首日，当日已不在该项内。
type WatchRelease struct {
	Origin    content.Origin
	Effective model.Date `json:",omitempty"`
}

// WatchEntry 是一项正式披露。调用方须核实签发主体、公告版本与授权。
// Through 是原公告明示的最后有效日，不能用资料采集日或周报截止日代填。
// 公告只有生效日时只确认当日，不把没有后续资料解释成永久有效。
type WatchEntry struct {
	Stock     MoveStock
	Kind      WatchKind
	Origin    content.Origin
	Effective model.Date `json:",omitempty"`
	Through   model.Date `json:",omitempty"`
	Release   *WatchRelease
}

// WatchQuery 限定所查业务日和独立的信息截止点。Stock 为空时列出该类名单中的所有已知证券。
type WatchQuery struct {
	Stock *MoveStock
	Kind  WatchKind
	Day   model.Date
	AsOf  time.Time
}

// WatchStatus 只针对单个公告项目，其他项目可能另有有效期。
type WatchStatus string

const (
	WatchUnknown  WatchStatus = "unknown"  // 披露依据或有效期间不足。
	WatchPending  WatchStatus = "pending"  // 尚未生效。
	WatchActive   WatchStatus = "active"   // 在公告确认的有效期内。
	WatchExpired  WatchStatus = "expired"  // 已超过原公告的截止日。
	WatchReleased WatchStatus = "released" // 已正式解除或撤销。
)

// WatchDetail 保留当时可见的公告与解除文件。不可确定的解除时点不会被当作仍然有效。
type WatchDetail struct {
	Entry  WatchEntry
	Status WatchStatus
}

// WatchReport 的 Active 是当天有效项在 Details 中的零基下标。
// Unknown 表示缺少公告、披露时点不确定或有未确定期间，不能以空集推断未被监控。
type WatchReport struct {
	Details []WatchDetail
	Active  []int
	Unknown bool
}

// WatchList 是获准的正式原件索引，不接收本地命中或来源标签。
type WatchList []WatchEntry

type watchKey struct {
	stock MoveStock
	id    content.ID
}

// Lookup 以公告身份去重并关联可见解除依据。较早时点不会泄露后来的解除文件。
func (list WatchList) Lookup(ctx context.Context, q WatchQuery) (WatchReport, error) {
	return list.lookup(ctx, q, false)
}

// indexed 时由文件的覆盖声明判断空集，仍保留所有公开时点不确定的记录缺口。
func (list WatchList) lookup(ctx context.Context, q WatchQuery, indexed bool) (WatchReport, error) {
	if q.Day.Validate() != nil || q.AsOf.IsZero() || q.Stock != nil && !q.Stock.valid() || q.Kind != WatchPriority && q.Kind != WatchRisk {
		return WatchReport{}, model.ErrInvalidRequest
	}
	var out WatchReport
	items := make(map[watchKey]WatchEntry)
	uncertain := make(map[watchKey]bool)
	for _, e := range list {
		if err := ctx.Err(); err != nil {
			return WatchReport{}, err
		}
		if e.Kind != q.Kind || q.Stock != nil && e.Stock != *q.Stock {
			continue
		}
		if !e.Stock.valid() {
			return WatchReport{}, model.ErrData
		}
		if e.Origin == (content.Origin{}) {
			out.Unknown = true
			continue
		}
		if e.Origin.Validate() != nil {
			return WatchReport{}, model.ErrData
		}
		visible, err := e.Origin.VisibleAt(q.AsOf)
		if err != nil {
			out.Unknown = true
			continue
		}
		if !visible {
			continue
		}
		if e.Effective != "" && e.Effective.Validate() != nil || e.Through != "" && (e.Through.Validate() != nil || e.Through < e.Effective) {
			return WatchReport{}, model.ErrData
		}
		e.Origin = e.Origin.Clone()
		key := watchKey{e.Stock, e.Origin.ID}
		if release := e.Release; release != nil {
			e.Release = nil
			ok, err := release.Origin.VisibleAt(q.AsOf)
			switch {
			case err != nil:
				uncertain[key] = true
			case ok:
				if release.Origin.Validate() != nil || release.Effective != "" && release.Effective.Validate() != nil {
					return WatchReport{}, model.ErrData
				}
				e.Release = &WatchRelease{Origin: release.Origin.Clone(), Effective: release.Effective}
			}
		}
		if old, ok := items[key]; ok {
			// 同项可能同时交付原公告和带解除依据的副本，只合并这一个增量。
			if old.Release == nil {
				old.Release = e.Release
			} else if e.Release == nil {
				e.Release = old.Release
			}
			if !reflect.DeepEqual(old, e) {
				return WatchReport{}, model.NewError(model.ErrData, model.ErrVersionConflict)
			}
		}
		items[key] = e
	}
	for key, e := range items {
		status := e.status(q.Day, uncertain[key])
		out.Details = append(out.Details, WatchDetail{Entry: e, Status: status})
		if status == WatchUnknown {
			out.Unknown = true
		}
	}
	slices.SortFunc(out.Details, func(a, b WatchDetail) int {
		x, y := a.Entry, b.Entry
		return cmp.Or(cmp.Compare(x.Stock.Instrument.Venue, y.Stock.Instrument.Venue),
			cmp.Compare(x.Stock.Instrument.Code, y.Stock.Instrument.Code), cmp.Compare(x.Stock.ID, y.Stock.ID),
			cmp.Compare(x.Effective, y.Effective), cmp.Compare(x.Origin.ID.Key(), y.Origin.ID.Key()))
	})
	for i, d := range out.Details {
		if d.Status == WatchActive {
			out.Active = append(out.Active, i)
		}
	}
	out.Unknown = out.Unknown || !indexed && len(out.Details) == 0
	return out, ctx.Err()
}

func (e WatchEntry) status(day model.Date, uncertain bool) WatchStatus {
	switch {
	case e.Release != nil && e.Release.Effective != "" && day >= e.Release.Effective:
		return WatchReleased
	case e.Through != "" && day > e.Through:
		return WatchExpired
	case e.Effective == "":
		return WatchUnknown
	case day < e.Effective:
		return WatchPending
	case uncertain || e.Release != nil && e.Release.Effective == "":
		return WatchUnknown
	case e.Through == "" && e.Release == nil && day > e.Effective:
		return WatchUnknown
	default:
		return WatchActive
	}
}
