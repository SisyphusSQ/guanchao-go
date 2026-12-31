package interaction

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/filepage"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func scope(v model.Venue, d *model.DateRange) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "day", Dates: d}
}

func describe(k Kind) func(Query) (guanchao.Scope, error) {
	return func(q Query) (guanchao.Scope, error) {
		if !q.valid(k) {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return scope(q.Venue, &q.Dates), nil
	}
}

var qaEndpoint = guanchao.NewEndpoint[Query, Thread]("interaction.qa", describe(QA))
var surveyEndpoint = guanchao.NewEndpoint[Query, Visit]("interaction.survey", describe(Survey))

// QAEndpoint 返回投资者问答端点。
func QAEndpoint() *guanchao.Endpoint[Query, Thread] {
	ep := *qaEndpoint
	return &ep
}

// SurveyEndpoint 返回机构调研端点。
func SurveyEndpoint() *guanchao.Endpoint[Query, Visit] {
	ep := *surveyEndpoint
	return &ep
}

type provider[T any] struct {
	idx      *Index
	kind     Kind
	run      func(context.Context, Query) (model.Result[T], error)
	identity func(T) any
}

func (p provider[T]) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[T], error) {
	r, err := p.run(ctx, q)
	if err != nil && r.Completeness == "" {
		return guanchao.Page[T]{}, err
	}
	binding := []any{p.idx.source, p.idx.snapshot, p.kind, q}
	return filepage.Slice(r, p.idx.snapshot, binding, p.identity, q.PageSize, cursor)
}

func (p provider[T]) register(c *guanchao.Client, ep *guanchao.Endpoint[Query, T], env guanchao.Environment) error {
	var scopes []guanchao.Scope
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		if supports(p.kind, venue) {
			scopes = append(scopes, scope(venue, nil))
		}
	}
	if p.idx == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, ep, p.idx.source, model.MethodFile, scopes, p, env)
}

// RegisterQA 注册用户自备的沪深问答档案。
func (idx *Index) RegisterQA(c *guanchao.Client) error {
	return idx.RegisterQAFor(c, guanchao.Local)
}

// RegisterQAFor 仅登记自备投资者问答资料获准的使用环境。
func (idx *Index) RegisterQAFor(c *guanchao.Client, env guanchao.Environment) error {
	return (provider[Thread]{idx, QA, idx.Questions, func(r Thread) any { return []any{r.Security, r.Instrument} }}).register(c, qaEndpoint, env)
}

// RegisterSurveys 注册用户自备的沪深北调研档案。
func (idx *Index) RegisterSurveys(c *guanchao.Client) error {
	return idx.RegisterSurveysFor(c, guanchao.Local)
}

// RegisterSurveysFor 仅登记自备机构调研资料获准的使用环境。
func (idx *Index) RegisterSurveysFor(c *guanchao.Client, env guanchao.Environment) error {
	return (provider[Visit]{idx, Survey, idx.Surveys, func(r Visit) any { return []any{r.Security, r.Instrument} }}).register(c, surveyEndpoint, env)
}
