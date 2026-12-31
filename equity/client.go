package equity

import (
	"context"
	"maps"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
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

// RegisterPlans 注册仅限本机使用的自备方案。
func (b *Book) RegisterPlans(c *guanchao.Client) error {
	return b.RegisterPlansFor(c, guanchao.Local)
}

// RegisterPlansFor 声明自备方案可用的环境，不注册实施事件。
func (b *Book) RegisterPlansFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, PlanEndpoint(), b.source, model.MethodCustom, b.scopes(), provider[PlanQuery, Plan](b.Plans), env)
}

// RegisterEvents 注册仅限本机使用的自备实施事件。
func (b *Book) RegisterEvents(c *guanchao.Client) error {
	return b.RegisterEventsFor(c, guanchao.Local)
}

// RegisterEventsFor 声明自备实施事件可用的环境，不注册方案查询。
func (b *Book) RegisterEventsFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, EventEndpoint(), b.source, model.MethodCustom, b.scopes(), provider[EventQuery, Event](b.Events), env)
}

func (q ShareQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.Date.Validate() != nil || !q.Class.valid() || !q.Scope.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	through, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	if err != nil || q.Date > through {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := scope(q.ID)
	s.Dates = &model.DateRange{Start: q.Date, End: q.Date}
	return s, validateID(q.ID)
}

func (q UnlockQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.Dates.Validate() != nil || !q.Class.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	switch q.View {
	case InitialSchedule, CurrentSchedule, ActualUnlocks, UnlockHistory:
	default:
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := scope(q.ID)
	s.Dates = &q.Dates
	return s, validateID(q.ID)
}

var (
	shareEndpoint  = guanchao.NewEndpoint[ShareQuery, Shares]("equity.capital", ShareQuery.describe)
	unlockEndpoint = guanchao.NewEndpoint[UnlockQuery, UnlockDay]("equity.unlock", UnlockQuery.describe)
)

// ShareEndpoint 返回单日股本查询端点。
func ShareEndpoint() *guanchao.Endpoint[ShareQuery, Shares] { ep := *shareEndpoint; return &ep }

// UnlockEndpoint 返回解禁日历查询端点。
func UnlockEndpoint() *guanchao.Endpoint[UnlockQuery, UnlockDay] { ep := *unlockEndpoint; return &ep }

// RegisterShares 仅在具有股本资料的场所注册股本查询。
func (b *CapitalBook) RegisterShares(c *guanchao.Client) error {
	return b.RegisterSharesFor(c, guanchao.Local)
}

// RegisterSharesFor 在调用方已确认可用的环境中注册自备股本资料。
func (b *CapitalBook) RegisterSharesFor(c *guanchao.Client, env guanchao.Environment) error {
	venues := make(map[model.Venue]guanchao.Scope)
	for key := range b.changes {
		venues[key.id.Venue] = scope(key.id)
	}
	return guanchao.RegisterFor(c, ShareEndpoint(), b.source, model.MethodCustom, slices.Collect(maps.Values(venues)), provider[ShareQuery, Shares](b.Shares), env)
}

// RegisterUnlocks 仅在具有解禁资料的场所注册解禁日历。
func (b *CapitalBook) RegisterUnlocks(c *guanchao.Client) error {
	return b.RegisterUnlocksFor(c, guanchao.Local)
}

// RegisterUnlocksFor 在调用方已确认可用的环境中注册自备解禁日历。
func (b *CapitalBook) RegisterUnlocksFor(c *guanchao.Client, env guanchao.Environment) error {
	venues := make(map[model.Venue]guanchao.Scope)
	for key := range b.unlocks {
		venues[key.id.Venue] = scope(key.id)
	}
	return guanchao.RegisterFor(c, UnlockEndpoint(), b.source, model.MethodCustom, slices.Collect(maps.Values(venues)), provider[UnlockQuery, UnlockDay](b.Unlocks), env)
}
