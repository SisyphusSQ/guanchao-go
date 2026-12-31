package equity

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// DateKind 指定事件筛选所依据的业务日期。
type DateKind string

const (
	EffectiveDate DateKind = "effective" // 实施日。
	RecordDate    DateKind = "record"    // 权益登记日。
	ExDate        DateKind = "ex"        // 除权除息日。
	ListingDate   DateKind = "listing"   // 新股上市日。
	CreditDate    DateKind = "credit"    // 现金或股份到账日。
)

// EventQuery 按闭区间查询当时已知且对应日期已到的实施项目。
// By 为空时按实施日。Kinds 为空时选择全部种类。
type EventQuery struct {
	ID    model.InstrumentID
	AsOf  time.Time
	Dates model.DateRange
	By    DateKind
	Kinds []Kind
}

func (d Dates) day(by DateKind) model.Date {
	switch by {
	case RecordDate:
		return d.Record
	case ExDate:
		return d.Ex
	case ListingDate:
		return d.Listing
	case CreditDate:
		return d.Credit
	default:
		return d.Effective
	}
}

func (a Action) applies(by DateKind) bool {
	// 不给定增推定除权或登记日，也不给现金推定新股上市日。
	if (by == ExDate || by == RecordDate) && a.Kind == Placement {
		return a.Dates.day(by) != "" || a.Planned.day(by) != ""
	}
	return by != ListingDate || a.Kind != CashDividend
}

func appendEvents(out *model.Result[Event], p Plan, q EventQuery, through model.Date) {
	for i, a := range p.Actions {
		if len(q.Kinds) > 0 && !slices.Contains(q.Kinds, a.Kind) {
			continue
		}
		if i > 0 && p.Actions[i-1].Kind == a.Kind {
			continue
		}
		if i+1 < len(p.Actions) && p.Actions[i+1].Kind == a.Kind {
			fail(out, q.ID, p.PlanID, p.Version, a.Kind, ErrPlanConflict)
			continue
		}
		if !a.applies(q.By) {
			continue
		}
		date := a.Dates.day(q.By)
		if date == "" {
			// 仅有计划时，届期前不产生事件，届期后没有执行依据则明确报缺。
			if planned := a.Planned.day(q.By); planned == "" || planned <= min(through, q.Dates.End) {
				fail(out, q.ID, p.PlanID, p.Version, a.Kind, ErrMissingDate)
			}
			continue
		}
		if date > through || !q.Dates.Contains(date) {
			continue
		}
		event := Event{Disclosure: p.Disclosure.clone(), Action: a.clone(), Date: date, By: q.By}
		if err := event.normalize(); err != nil {
			event.Issue = "invalid_terms"
			if errors.Is(err, ErrMissingBase) {
				event.Issue = "missing_base"
			}
			event.PerShare = nil
			fail(out, q.ID, p.PlanID, p.Version, a.Kind, err)
		}
		out.Records = append(out.Records, model.Record[Event]{Value: event, Meta: p.metadata(out.Meta)})
	}
}

// Events 逐个方案选择截至 AsOf 的最新可知版，只检查正式实施条款。
// 按上海当地业务日、方案号、种类排序。不同项目不合并，保留每项出处与原始基数。
func (b *Book) Events(ctx context.Context, q EventQuery) (model.Result[Event], error) {
	var out model.Result[Event]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	if q.By == "" {
		q.By = EffectiveDate
	}
	out.Meta = provenance(b.source, q.ID, &q.Dates)
	out.Meta.Origin = model.OriginDerived
	byPlan := b.plans[q.ID]
	if len(byPlan) == 0 {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	through, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	if err != nil {
		return model.Result[Event]{}, model.NewError(model.ErrInvalidRequest, err)
	}
	if q.Dates.Start > through {
		return finish(out)
	}
	for _, name := range planNames(byPlan, "") {
		if err := ctx.Err(); err != nil {
			return model.Result[Event]{}, err
		}
		versions, err := known(byPlan[name], q.AsOf)
		if err != nil {
			fail(&out, q.ID, name, "", "", err)
			continue
		}
		if len(versions) == 0 {
			continue
		}
		p := versions[len(versions)-1]
		if p.Stage == Implemented {
			appendEvents(&out, p, q, through)
		}
	}
	slices.SortFunc(out.Records, func(a, b model.Record[Event]) int {
		x, y := a.Value, b.Value
		return cmp.Or(cmp.Compare(x.Date, y.Date), cmp.Compare(x.PlanID, y.PlanID), cmp.Compare(x.Action.Kind, y.Action.Kind))
	})
	return finish(out)
}
