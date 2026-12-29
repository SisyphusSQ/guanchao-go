package equity

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func scope(id model.InstrumentID) guanchao.Scope {
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "event"}
}

func (q PlanQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.ID), validateID(q.ID)
}

func (q EventQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	switch q.By {
	case "", EffectiveDate, RecordDate, ExDate, ListingDate, CreditDate:
	default:
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for _, k := range q.Kinds {
		if !k.valid() {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	s := scope(q.ID)
	s.Dates = &q.Dates
	return s, validateID(q.ID)
}

var (
	planEndpoint  = guanchao.NewEndpoint[PlanQuery, Plan]("equity.plans", PlanQuery.describe)
	eventEndpoint = guanchao.NewEndpoint[EventQuery, Event]("equity.events", EventQuery.describe)
)

// PlanEndpoint 返回方案披露查询端点。
func PlanEndpoint() *guanchao.Endpoint[PlanQuery, Plan] { ep := *planEndpoint; return &ep }

// EventEndpoint 返回实施事件端点。
func EventEndpoint() *guanchao.Endpoint[EventQuery, Event] { ep := *eventEndpoint; return &ep }

type provider[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (f provider[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, guanchao.ErrCursor
	}
	result, err := f(ctx, q)
	if result.Completeness != "" {
		err = nil
	}
	return guanchao.Page[T]{Result: result}, err
}

func (b *Book) scopes() []guanchao.Scope {
	seen := make(map[model.Venue]bool)
	var out []guanchao.Scope
	for id := range b.plans {
		if !seen[id.Venue] {
			out = append(out, scope(id))
			seen[id.Venue] = true
		}
	}
	return out
}

// RegisterPlans 把自有方案资料注册为独立的本地自定义来源。
func (b *Book) RegisterPlans(c *guanchao.Client) error {
	return guanchao.Register(c, PlanEndpoint(), b.source, model.MethodCustom, b.scopes(), provider[PlanQuery, Plan](b.Plans))
}

// RegisterEvents 注册本地实施事件查询，不启用内置网络来源。
func (b *Book) RegisterEvents(c *guanchao.Client) error {
	return guanchao.Register(c, EventEndpoint(), b.source, model.MethodCustom, b.scopes(), provider[EventQuery, Event](b.Events))
}
