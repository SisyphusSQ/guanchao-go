package flow

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 未登记频率只在同名自有来源已注册此能力时解释为缺覆盖，不能掩盖未知来源或其他权限错误。
func readObservations[Q flowRequest[T], T timedFlow, R any](ctx context.Context, c *guanchao.Client, sel guanchao.Selection,
	ep *guanchao.Endpoint[Q, T], name string, q Q, asOf time.Time, out *Observations[R], normalize func(T) (R, error)) error {
	raw, err := guanchao.Query(ctx, c, ep, sel, q)
	if err != nil {
		out.Result.Meta, out.Result.Completeness, out.Result.Failures = raw.Meta, raw.Completeness, raw.Failures
		if raw.Completeness == "" && sel.Method == model.MethodCustom && err == model.ErrUnsupported {
			for _, known := range c.Capabilities(sel.Source) {
				if known.Name == name && known.Method == sel.Method {
					scope, _ := q.scope()
					out.Result.Meta = model.Provenance{Source: sel.Source, Method: sel.Method, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: scope.Market, Dates: scope.Dates}}
					out.Result.Completeness = model.NotCovered
					return nil
				}
			}
		}
		return err
	}
	if err := selectObservations(ctx, raw, asOf, out, q.matches, normalize); err != nil {
		*out = Observations[R]{}
		return err
	}
	return nil
}

type flowRequest[T any] interface {
	scope() (guanchao.Scope, error)
	matches(T) bool
}

type observationSource[Q flowRequest[T], T interface{ clone() T }] struct {
	name      string
	size      int
	rows      []T
	positions func(Q) []int
	scopes    []guanchao.Scope
	ep        *guanchao.Endpoint[Q, T]
}

func newObservations[Q flowRequest[T], T interface{ clone() T }](name string, size int, rows []T, ep *guanchao.Endpoint[Q, T], request func(T) Q) (*observationSource[Q, T], error) {
	if size < 1 || len(rows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	s := &observationSource[Q, T]{name: name, size: size, ep: ep}
	seen := make(map[guanchao.Scope]bool)
	for _, row := range rows {
		req := request(row)
		scope, err := req.scope()
		if err != nil || !req.matches(row) {
			return nil, model.ErrInvalidRequest
		}
		scope.Dates = nil
		if !seen[scope] {
			seen[scope] = true
			s.scopes = append(s.scopes, scope)
		}
		s.rows = append(s.rows, row.clone())
	}
	if s.meta(s.scopes[0]).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	return s, nil
}

func (s *observationSource[Q, T]) meta(scope guanchao.Scope) model.Provenance {
	precision := model.PrecisionDate
	if scope.Granularity == string(PerMinute) {
		precision = model.PrecisionMinute
	}
	if scope.Granularity == string(Snapshot) {
		precision = model.PrecisionUnknown
	}
	return model.Provenance{Source: s.name, Method: model.MethodCustom, Precision: precision, Origin: model.OriginRaw, Coverage: model.Coverage{Market: scope.Market, Dates: scope.Dates}}
}

// Register 仅在本机登记资料中实际存在的市场、场所、资产与频率组合。
func (s *observationSource[Q, T]) Register(c *guanchao.Client) error {
	return s.RegisterFor(c, guanchao.Local)
}

// RegisterFor 显式声明自有资料获准运行的环境。不会增加证券、时段或接入方式。
func (s *observationSource[Q, T]) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if s == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, s.ep, s.name, model.MethodCustom, s.scopes, s, env)
}

// FetchPage 按原始行号分页。历史查询仍须按实际可知时间选版。
func (s *observationSource[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	var p guanchao.Page[T]
	if err := ctx.Err(); err != nil {
		return p, err
	}
	if s == nil || s.size <= 0 {
		return p, model.ErrInvalidRequest
	}
	scope, err := q.scope()
	if err != nil {
		return p, err
	}
	p.Result.Meta = s.meta(scope)
	var positions []int
	if s.positions != nil {
		positions = s.positions(q)
	}
	if err := readIndexedPage(ctx, &p, cursor, s.size, s.rows, positions, q.matches); err != nil {
		return guanchao.Page[T]{}, err
	}
	return p, nil
}
