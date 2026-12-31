package sector

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func (d *Directory) selectRelease(q Query) (*release, error) {
	var found *release
	var snapshots, ranged, unpublished bool
	for _, w := range d.windows {
		k := w.key
		if k.Market != q.Key.Market || k.System != q.Key.System || k.Kind != q.Key.Kind || q.Key.Version != "" && k.Version != q.Key.Version {
			continue
		}
		snapshots = snapshots || w.snapshot
		ranged = ranged || !w.snapshot
		if !w.dates.Contains(q.Day) {
			continue
		}
		times := make([]model.VersionTimes, len(w.releases))
		for i, r := range w.releases {
			times[i].Published = r.Published
		}
		i, err := model.LatestKnown(times, q.AsOf)
		if err != nil {
			return nil, err
		}
		if i < 0 {
			unpublished = true
			continue
		}
		if found != nil {
			return nil, model.ErrVersionConflict
		}
		found = &w.releases[i]
	}
	switch {
	case found != nil:
		return found, nil
	case unpublished:
		return nil, ErrNotPublished
	case snapshots && !ranged:
		return nil, ErrSnapshotOnly
	default:
		return nil, model.ErrNotCovered
	}
}

func clonePublication(p model.Publication) model.Publication {
	if p.At != nil {
		at := *p.At
		p.At = &at
	}
	return p
}

// 已生效但尚未公开的调出，在历史回放中仍按当时已知资料处理。
// 不将尚未披露的退出时间或证据放入结果，避免提前泄露后续变更。
func (a Assignment) visible(q Query) (Path, bool, error) {
	if a.Enter.Day > q.Day {
		return Path{}, false, nil
	}
	visible, err := a.Enter.Published.VisibleAt(q.AsOf)
	if err != nil || !visible {
		return Path{}, false, err
	}
	p := Path{Enter: a.Enter}
	p.Enter.Published = clonePublication(p.Enter.Published)
	if a.Leave != nil {
		known, err := a.Leave.Published.VisibleAt(q.AsOf)
		withdrawal := q.Key.Kind == Concept && a.Leave.Day == q.Day
		if a.Leave.Day <= q.Day && (err != nil || known && !withdrawal) {
			return Path{}, false, err
		}
		if known {
			leave := *a.Leave
			leave.Published = clonePublication(leave.Published)
			p.Leave = &leave
		}
	}
	return p, true, nil
}

func (r *release) paths(q Query, id security.ID) ([]Path, []Assignment, []Issue) {
	var issues []Issue
	var paths []Path
	var withdrawals []Assignment
	type key struct {
		code      string
		withdrawn bool
	}
	seen := map[key]Assignment{}
	for _, a := range r.byID[id] {
		problem := func(p Problem) {
			issues = append(issues, Issue{Problem: p, ID: id, Code: a.Code, Row: a.row})
		}
		path, visible, err := a.visible(q)
		if err != nil {
			problem(Uncertain)
			continue
		}
		if !visible {
			continue
		}
		n, ok := r.byCode[a.Code]
		if !ok {
			problem(UnknownClass)
			continue
		}
		// 只比较已可知的边界。重复行幂等，不以输入顺序解决冲突。
		row := Assignment{ID: id, Code: a.Code, Enter: path.Enter, Leave: path.Leave}
		k := key{code: a.Code, withdrawn: path.Leave != nil && path.Leave.Day == q.Day}
		if prev, exists := seen[k]; exists && reflect.DeepEqual(prev, row) {
			continue
		} else if exists || r.Key.Kind == Industry && len(seen) > 0 {
			problem(Conflict)
			continue
		}
		// 同日重新纳入可以和调出并列，更早已在列则与本次调出重叠。
		if other, ok := seen[key{code: a.Code, withdrawn: !k.withdrawn}]; ok && other.Enter.Day < q.Day && row.Enter.Day < q.Day {
			problem(Conflict)
			continue
		}
		seen[k] = row
		matched := q.Code == ""
		path.Nodes = make([]Node, n.Level)
		for n.Level > 0 {
			path.Nodes[n.Level-1] = n
			matched = matched || n.Code == q.Code
			n = r.byCode[n.Parent]
		}
		if matched && k.withdrawn {
			withdrawals = append(withdrawals, row)
		} else if matched {
			paths = append(paths, path)
		}
	}
	// 行业必须能确认唯一的一条路径，不能在筛选具体代码后才检查互斥。
	if len(issues) > 0 {
		if r.Key.Kind == Industry {
			return nil, nil, issues
		}
		// 多标签只隔离有冲突或不确定的直接分类，保留其余路径。
		affected := func(code string) bool {
			return slices.ContainsFunc(issues, func(i Issue) bool { return i.Code == code })
		}
		paths = slices.DeleteFunc(paths, func(p Path) bool { return affected(p.Nodes[len(p.Nodes)-1].Code) })
		withdrawals = slices.DeleteFunc(withdrawals, func(row Assignment) bool { return affected(row.Code) })
	}
	return paths, withdrawals, issues
}

func (d *Directory) view(ctx context.Context, q Query) (View, error) {
	if err := ctx.Err(); err != nil {
		return View{}, err
	}
	r, err := d.selectRelease(q)
	if err != nil {
		return View{}, err
	}
	if _, ok := r.byCode[q.Code]; q.Code != "" && !ok {
		return View{}, UnknownClass
	}
	v := View{Header: r.Header, Day: q.Day, Nodes: slices.Clone(r.nodes)}
	v.Published = clonePublication(v.Published)
	if v.Collected != nil && !v.Collected.Time().After(q.AsOf) {
		at := *v.Collected
		v.Collected = &at
	} else {
		v.Collected = nil
	}
	if !v.Complete {
		v.Issues = append(v.Issues, Issue{Problem: Incomplete})
	}
	ids := []security.ID{q.ID}
	if q.ID == "" {
		ids = slices.Sorted(maps.Keys(r.byID))
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return View{}, err
		}
		paths, withdrawals, issues := r.paths(q, id)
		for _, issue := range issues {
			if issue.Problem == Uncertain {
				// 只能确认存在时点疑问，不能提前披露可能尚未公布的归属。
				issue.ID, issue.Code = "", ""
			}
			v.Issues = append(v.Issues, issue)
		}
		if len(paths) == 0 && len(withdrawals) == 0 && q.ID == "" {
			continue
		}
		current, err := d.securities.Resolve(ctx, security.Query{
			Market: q.Key.Market, Asset: model.AssetStock, Day: q.Day, AsOf: q.AsOf, ID: id,
		})
		if err != nil {
			if ctx.Err() != nil {
				return View{}, ctx.Err()
			}
			v.Issues = append(v.Issues, Issue{Problem: UnknownSecurity, ID: id})
			continue
		}
		v.Withdrawals = append(v.Withdrawals, withdrawals...)
		if len(paths) != 0 {
			v.Members = append(v.Members, Member{ID: id, Instrument: current.Instrument, Paths: paths})
		}
	}
	return v, ctx.Err()
}

func (d *Directory) meta(market model.Market, dates model.DateRange) model.Provenance {
	return model.Provenance{Source: d.source, Method: model.MethodFile, Origin: model.OriginDerived,
		Precision: model.PrecisionDate, Coverage: model.Coverage{Market: market, Dates: &dates}}
}

// Members 从同一个截面按 ID 或分类代码筛选。有效但没有成员的板块仍返回当日字典。
func (d *Directory) Members(ctx context.Context, q Query) (model.Result[View], error) {
	if !q.valid() {
		return model.Result[View]{}, model.ErrInvalidRequest
	}
	return d.query(ctx, q, []model.Date{q.Day})
}

// History 只回放请求的日期。每天独立选择档案，跨版本不合并同名板块。
func (d *Directory) History(ctx context.Context, q HistoryRequest) (model.Result[View], error) {
	if !q.valid() {
		return model.Result[View]{}, model.ErrInvalidRequest
	}
	return d.query(ctx, Query{Key: q.Key, ID: q.ID, AsOf: q.AsOf}, q.Days)
}

func (d *Directory) query(ctx context.Context, q Query, days []model.Date) (model.Result[View], error) {
	result := model.Result[View]{Meta: d.meta(q.Key.Market, model.DateRange{Start: days[0], End: days[len(days)-1]})}
	missing := true
	for _, day := range days {
		q.Day = day
		view, err := d.view(ctx, q)
		meta := d.meta(q.Key.Market, model.DateRange{Start: day, End: day})
		fail := func(kind model.ErrorKind, cause error) {
			result.Failures = append(result.Failures, model.Failure{Coverage: meta.Coverage, Object: "sector", Err: model.NewError(kind, cause)})
		}
		if err != nil {
			if ctx.Err() != nil {
				return model.Result[View]{}, ctx.Err()
			}
			if errors.Is(err, model.ErrVersionConflict) || errors.Is(err, model.ErrTimeUncertain) {
				missing = false
				fail(model.ErrData, err)
			} else {
				fail(model.ErrNotCovered, err)
			}
			continue
		}
		meta.Collected = view.Collected
		result.Records = append(result.Records, model.Record[View]{Value: view, Meta: &meta})
		for _, issue := range view.Issues {
			switch issue.Problem {
			case Conflict:
				fail(model.ErrData, issue.Problem)
			case Uncertain:
				fail(model.ErrNotCovered, errors.Join(issue.Problem, model.ErrTimeUncertain))
			default:
				fail(model.ErrNotCovered, issue.Problem)
			}
		}
	}
	switch {
	case len(result.Failures) == 0:
		result.Completeness = model.Complete
	case len(result.Records) > 0:
		result.Completeness = model.Partial
	case missing:
		var causes []error
		for _, f := range result.Failures {
			causes = append(causes, f.Err)
		}
		result.Completeness, result.Failures = model.NotCovered, nil
		return result, model.NewError(model.ErrNotCovered, errors.Join(causes...))
	default:
		result.Completeness = model.Failed
	}
	return result, result.Err()
}
