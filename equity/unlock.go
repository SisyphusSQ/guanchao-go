package equity

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Unlock 以 PlanID 标识独立解禁批次。不同批次或分次执行须单独标识。
// Planned 记录本版拟上市流通日，RestrictionEnd 单独记录来源给出的锁定期届满日。
// Actual 只填已确认的实际上市流通日。Amount 为本版披露的计划或实际解禁数量。
type Unlock struct {
	Disclosure
	Class          ShareClass
	Stage          Stage
	Planned        model.Date `json:",omitempty"`
	RestrictionEnd model.Date `json:",omitempty"`
	Actual         model.Date `json:",omitempty"`
	Amount         model.Value
	Category       string `json:",omitempty"` // 原始限售类型，例如首发、定增或激励。
}

// UnlockView 选择解禁日历的时间轴和版本。
type UnlockView string

const (
	InitialSchedule UnlockView = "initial" // 已收录的首份原计划，供对照，不代表仍有效。
	CurrentSchedule UnlockView = "current" // 截止时点最新且未撤销或执行的计划。
	ActualUnlocks   UnlockView = "actual"  // 已执行的最新确认版，按实际日期。
	UnlockHistory   UnlockView = "history" // 按披露日列所有已知版本，含无新日期的延期、取消。
)

// UnlockQuery 限定证券、股份类别、闭区间和可知截止时刻。View 必填。
type UnlockQuery struct {
	ID    model.InstrumentID
	Class ShareClass
	Dates model.DateRange
	AsOf  time.Time
	View  UnlockView
}

// UnlockDay 按日期、阶段汇总不同批次，Amount 为归一到股的解禁量。
// 公告历史只列原始版本 Items，不汇总重复披露的数量。
type UnlockDay struct {
	ID     model.InstrumentID
	Class  ShareClass
	View   UnlockView
	Date   model.Date
	Stage  Stage
	Amount *model.Value `json:",omitempty"`
	Items  []Unlock
}

func (u Unlock) clone() Unlock {
	u.Disclosure = u.Disclosure.clone()
	u.Amount.Number = copyOf(u.Amount.Number)
	return u
}

func (u Unlock) announcementDay() (model.Date, error) {
	if u.Published.At != nil {
		return model.DateAt(u.Published.At.Time(), "Asia/Shanghai")
	}
	return u.Published.Day, u.Published.Day.Validate()
}

func (u Unlock) validate() error {
	if err := u.Disclosure.validate(); err != nil {
		return err
	}
	if !u.Class.valid() {
		return model.ErrInvalidRequest
	}
	for _, d := range []model.Date{u.Planned, u.RestrictionEnd, u.Actual} {
		if d != "" && d.Validate() != nil {
			return model.ErrInvalidTime
		}
	}
	switch u.Stage {
	case Proposed, Revised, Approved:
		if u.Planned == "" {
			return ErrMissingDate
		}
	case Cancelled, Postponed:
	case Implemented:
		if u.Actual == "" {
			return ErrMissingDate
		}
		if day, err := u.announcementDay(); err == nil && day < u.Actual {
			return model.ErrInvalidTime
		}
	default:
		return model.ErrInvalidRequest
	}
	if u.Stage != Implemented && u.Actual != "" {
		return model.ErrInvalidRequest
	}
	return checkUnit(u.Amount)
}

func (q UnlockQuery) entries(history []Unlock) []Unlock {
	if len(history) == 0 || q.View == UnlockHistory {
		return history
	}
	u := history[len(history)-1]
	switch q.View {
	case InitialSchedule:
		if history[0].Stage == Proposed || history[0].Stage == Approved {
			return history[:1]
		}
	case CurrentSchedule:
		if u.Stage != Implemented && u.Stage != Cancelled && u.Planned != "" {
			return history[len(history)-1:]
		}
	case ActualUnlocks:
		if u.Stage == Implemented {
			return history[len(history)-1:]
		}
	}
	return nil
}

func (d *UnlockDay) append(u Unlock) error {
	if d.View != UnlockHistory {
		n, err := asShares(u.Amount)
		if err != nil {
			return err
		}
		if n.Number.Sign() <= 0 {
			return model.ErrInvalidValue
		}
		if d.Amount != nil {
			sum, err := d.Amount.Number.Add(*n.Number)
			if err != nil {
				return err
			}
			n.Number = &sum
		}
		d.Amount = &n
	}
	d.Items = append(d.Items, u.clone())
	return nil
}

// Unlocks 只汇总所选口径下独立批次的解禁量，不改写股本。披露历史按公告日筛选，
// 其余视图按相应业务日筛选，允许看到未来计划，不能看到未来实际执行。
func (b *CapitalBook) Unlocks(ctx context.Context, q UnlockQuery) (model.Result[UnlockDay], error) {
	var out model.Result[UnlockDay]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = provenance(b.source, q.ID, &q.Dates)
	if q.View != UnlockHistory {
		out.Meta.Origin = model.OriginDerived
	}
	type key struct {
		date  model.Date
		stage Stage
	}
	byDay := make(map[key]*UnlockDay)
	byPlan := b.unlocks[unlockKey{q.ID, q.Class}]
	covered := false
	for _, name := range planNames(byPlan, "") {
		if err := ctx.Err(); err != nil {
			return model.Result[UnlockDay]{}, err
		}
		history, err := known(byPlan[name], q.AsOf)
		if err != nil {
			fail(&out, q.ID, name, "", "", err)
			continue
		}
		covered = covered || len(history) > 0
		for _, u := range q.entries(history) {
			day := u.Planned
			switch q.View {
			case ActualUnlocks:
				day = u.Actual
			case UnlockHistory:
				day, err = u.announcementDay()
				if err != nil {
					fail(&out, q.ID, name, u.Version, "", err)
					continue
				}
			}
			if !q.Dates.Contains(day) {
				continue
			}
			k := key{day, u.Stage}
			d := byDay[k]
			if d == nil {
				d = &UnlockDay{ID: q.ID, Class: q.Class, View: q.View, Date: day, Stage: u.Stage}
			}
			if err := d.append(u); err != nil {
				fail(&out, q.ID, name, u.Version, "", err)
				continue
			}
			byDay[k] = d
		}
	}
	if !covered && len(out.Failures) == 0 {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	for _, d := range byDay {
		out.Records = append(out.Records, model.Record[UnlockDay]{Value: *d})
	}
	slices.SortFunc(out.Records, func(a, b model.Record[UnlockDay]) int {
		return cmp.Or(cmp.Compare(a.Value.Date, b.Value.Date), cmp.Compare(a.Value.Stage, b.Value.Stage))
	})
	return finish(out)
}
