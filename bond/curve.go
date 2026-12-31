package bond

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// CurveQuery 使用显式交易日，Days 不必连续。Tenor 为空取每天全部已列节点，
// 非空只查该期限。不会生成交易日或把上次观测移至今天。
type CurveQuery struct {
	CurveKey
	Days  []model.Date
	Tenor Tenor
	AsOf  time.Time
}

func (q CurveQuery) span() (*model.DateRange, error) {
	if len(q.Days) == 0 || q.AsOf.IsZero() || !q.CurveKey.valid() {
		return nil, model.ErrInvalidRequest
	}
	if q.Tenor != "" {
		if _, err := q.Tenor.parse(); err != nil {
			return nil, err
		}
	}
	seen := make(map[model.Date]bool, len(q.Days))
	for _, d := range q.Days {
		if d.Validate() != nil || seen[d] {
			return nil, model.ErrInvalidRequest
		}
		seen[d] = true
	}
	return &model.DateRange{Start: slices.Min(q.Days), End: slices.Max(q.Days)}, nil
}

// SpreadQuery 计算 CurveQuery 中指定曲线减去 Subtract。
// 只支持一边国债、一边信用债。同一交易日按确切期限对齐。
type SpreadQuery struct {
	CurveQuery
	Subtract CurveKey
}

func (q SpreadQuery) span() (*model.DateRange, error) {
	k := q.Subtract
	if !k.valid() {
		return nil, model.ErrInvalidRequest
	}
	if q.Kind == k.Kind || q.Market != k.Market || q.Zone != k.Zone || q.Currency != k.Currency || q.Convention != k.Convention || q.YieldType != k.YieldType {
		return nil, ErrCurveBasis
	}
	return q.CurveQuery.span()
}

// CurvePoint 保留请求的日期和期限，实际来源期限在 Node 中。
// Edition 为空表示没有可确认的该日版本；Node 为空表示该版没有目标期限。
// 若 Node.Observed 不同于 Date，仍可审查原始点，但它不能参加当日计算。
type CurvePoint struct {
	CurveKey
	Date    model.Date
	Tenor   Tenor
	Edition *Edition
	Node    *CurveNode
}

// Spread 是 Left 减 Right，每 0.01 个百分点为一个基点。缺数时 BasisPoints 为空。
type Spread struct {
	Left, Right CurvePoint
	BasisPoints *model.Decimal
}

func (b *Curves) selectDay(key CurveKey, day model.Date, asOf time.Time) (*curveSheet, error) {
	versions := b.rows[key][day]
	i, err := choose(versions, func(s *curveSheet) Edition { return s.Edition }, day, asOf)
	if err != nil {
		return nil, err
	}
	if i < 0 {
		return nil, ErrCurveMissing
	}
	return versions[i], nil
}

type gridNode struct {
	term
	label Tenor
	end   time.Time
}

// 只有排序用到日历。月末截到目标月末，绝不把 30D 当成 1M。
func (t term) endAt(start time.Time) time.Time {
	if t.days {
		return start.AddDate(0, 0, t.n)
	}
	y, m, d := start.Date()
	last := time.Date(y, m+time.Month(t.n)+1, 0, 0, 0, 0, 0, time.UTC)
	return time.Date(last.Year(), last.Month(), min(d, last.Day()), 0, 0, 0, 0, time.UTC)
}

func grid(day model.Date, requested Tenor, sheets ...*curveSheet) []gridNode {
	if requested != "" {
		k, _ := requested.parse() // span 已校验。
		return []gridNode{{term: k, label: requested}}
	}
	start, _ := time.Parse(time.DateOnly, string(day))
	seen := make(map[term]bool)
	var nodes []gridNode
	for _, s := range sheets {
		if s == nil {
			continue
		}
		for k, v := range s.nodes {
			if !seen[k] {
				nodes = append(nodes, gridNode{k, v.Tenor, k.endAt(start)})
				seen[k] = true
			}
		}
	}
	slices.SortFunc(nodes, func(a, b gridNode) int {
		return cmp.Or(a.end.Compare(b.end), cmp.Compare(a.label, b.label))
	})
	return nodes
}

func (s *curveSheet) point(key CurveKey, day model.Date, n gridNode) (CurvePoint, error) {
	p := CurvePoint{CurveKey: key, Date: day, Tenor: n.label}
	if s == nil {
		// 整版缺口按日记录一次。
		return p, nil
	}
	e := s.Edition.clone()
	p.Edition = &e
	row, ok := s.nodes[n.term]
	if ok {
		row.Yield.Number = clone(row.Yield.Number)
		p.Node = &row
	}
	var err error
	if !ok || row.Yield.Number == nil {
		err = ErrNodeMissing
	}
	if ok && row.Observed != day {
		err = errors.Join(ErrCurveStale, err)
	}
	return p, err
}

func curveFailure[T any](r *model.Result[T], day model.Date, object string, err error) {
	if err == nil {
		return
	}
	cause := asFailure(err)
	if errors.Is(err, model.ErrDecimalOverflow) || errors.Is(err, model.ErrInexact) {
		cause = model.NewError(model.ErrData, err)
	}
	r.Failures = append(r.Failures, model.Failure{Object: object, Coverage: model.Coverage{Market: r.Meta.Coverage.Market, Dates: &model.DateRange{Start: day, End: day}}, Err: cause})
}

func curveResult[T any](r model.Result[T]) (model.Result[T], error) {
	switch {
	case len(r.Records) == 0:
		r.Completeness = model.Failed
	case len(r.Failures) > 0:
		r.Completeness = model.Partial
	default:
		r.Completeness = model.Complete
	}
	return r, r.Err()
}

// Lookup 按交易日和期限升序返回档案中的原始节点。缺失和未更新会保留可用依据并报告错误。
func (b *Curves) Lookup(ctx context.Context, q CurveQuery) (model.Result[CurvePoint], error) {
	var out model.Result[CurvePoint]
	if b == nil {
		return out, model.ErrInvalidRequest
	}
	span, err := q.span()
	if err != nil {
		return out, err
	}
	out.Meta = provenance(b.source, q.Market, span)
	out.Meta.Method, out.Meta.Origin = model.MethodFile, model.OriginRaw
	days := slices.Clone(q.Days)
	slices.Sort(days)
	for _, day := range days {
		if err := ctx.Err(); err != nil {
			return model.Result[CurvePoint]{}, err
		}
		s, err := b.selectDay(q.CurveKey, day, q.AsOf)
		if err != nil {
			curveFailure(&out, day, "curve", err)
			continue
		}
		for _, n := range grid(day, q.Tenor, s) {
			if err := ctx.Err(); err != nil {
				return model.Result[CurvePoint]{}, err
			}
			p, err := s.point(q.CurveKey, day, n)
			curveFailure(&out, day, "curve."+string(n.label), err)
			out.Records = append(out.Records, model.Record[CurvePoint]{Value: p})
		}
	}
	return curveResult(out)
}

func difference(a, b model.Value) (*model.Decimal, error) {
	x, err := a.Convert(model.UnitBasisPoint, nil)
	if err != nil {
		return nil, err
	}
	y, err := b.Convert(model.UnitBasisPoint, nil)
	if err != nil {
		return nil, err
	}
	diff, err := x.Normalized.Number.Sub(*y.Normalized.Number)
	if err != nil {
		return nil, err
	}
	return &diff, nil
}

// Spreads 在相同截止时刻独立选择两条整版曲线。全期限时返回两边的并集，
// 即使仅一边有报价也不丢弃。只有两边都有当日实值才计算基点差。
func (b *Curves) Spreads(ctx context.Context, q SpreadQuery) (model.Result[Spread], error) {
	var out model.Result[Spread]
	if b == nil {
		return out, model.ErrInvalidRequest
	}
	span, err := q.span()
	if err != nil {
		return out, err
	}
	out.Meta = provenance(b.source, q.Market, span)
	out.Meta.Method = model.MethodCompute
	days := slices.Clone(q.Days)
	slices.Sort(days)
	for _, day := range days {
		if err := ctx.Err(); err != nil {
			return model.Result[Spread]{}, err
		}
		left, lerr := b.selectDay(q.CurveKey, day, q.AsOf)
		right, rerr := b.selectDay(q.Subtract, day, q.AsOf)
		curveFailure(&out, day, "left", lerr)
		curveFailure(&out, day, "right", rerr)
		if left == nil && right == nil {
			continue
		}
		for _, n := range grid(day, q.Tenor, left, right) {
			if err := ctx.Err(); err != nil {
				return model.Result[Spread]{}, err
			}
			a, errA := left.point(q.CurveKey, day, n)
			z, errB := right.point(q.Subtract, day, n)
			curveFailure(&out, day, "left."+string(n.label), errA)
			curveFailure(&out, day, "right."+string(n.label), errB)
			v := Spread{Left: a, Right: z}
			if left != nil && right != nil && errA == nil && errB == nil {
				v.BasisPoints, err = difference(a.Node.Yield, z.Node.Yield)
				curveFailure(&out, day, "spread."+string(n.label), err)
			}
			out.Records = append(out.Records, model.Record[Spread]{Value: v})
		}
	}
	return curveResult(out)
}
