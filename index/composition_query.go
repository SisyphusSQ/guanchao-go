package index

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func (d *Directory) composition(q CompositionRequest) (entry, error) {
	if !q.valid() {
		return entry{}, model.ErrInvalidRequest
	}
	e, ok := d.data[q.Key]
	if !ok || !e.info.Effective.Contains(q.Day) {
		return entry{}, model.ErrNotCovered
	}
	visible, err := e.info.Evidence.Published.VisibleAt(q.AsOf)
	if err != nil {
		return entry{}, err
	}
	if !visible {
		return entry{}, ErrNotPublished
	}
	return e, nil
}

// 同日同类文件为同一事实的不同版本。只在可见版本中选，不能先看新版的结束日。
func selectFiles(files []MemberFile, q CompositionRequest) ([]MemberFile, error) {
	type group struct {
		day  model.Date
		kind ListKind
	}
	grouped := map[group][]MemberFile{}
	hasSnapshot, hasBase, unpublished := false, false, false
	for _, f := range files {
		start := f.Window.Dates.Start
		if f.Kind == FullList {
			if f.Window.Snapshot {
				hasSnapshot = true
			} else {
				hasBase = true
			}
		}
		if start <= q.Day {
			k := group{start, f.Kind}
			grouped[k] = append(grouped[k], f)
		}
	}
	var keys []group
	for k := range grouped {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b group) int {
		if a.day != b.day {
			return cmp.Compare(b.day, a.day)
		}
		return cmp.Compare(a.kind, b.kind)
	})
	var selected []MemberFile
	for _, k := range keys {
		versions := grouped[k]
		times := make([]model.VersionTimes, len(versions))
		for i, v := range versions {
			times[i].Published = v.Evidence.Published
		}
		i, err := model.LatestKnown(times, q.AsOf)
		if err != nil {
			return nil, err
		}
		if i < 0 {
			if k.kind == FullList {
				unpublished = true
			}
			continue
		}
		f := versions[i]
		if f.Kind == FullList {
			if !f.Window.Dates.Contains(q.Day) {
				if f.Window.Snapshot {
					return nil, ErrSnapshotOnly
				}
				return nil, model.ErrNotCovered
			}
			if len(selected) > 0 && selected[len(selected)-1].Window.Dates.Start == k.day {
				return nil, model.ErrVersionConflict
			}
			selected = append(selected, f)
			slices.Reverse(selected)
			return selected, nil
		}
		if f.Window.Dates.Contains(q.Day) {
			selected = append(selected, f)
		}
	}
	if unpublished {
		return nil, ErrNotPublished
	}
	if hasSnapshot && !hasBase {
		return nil, ErrSnapshotOnly
	}
	return nil, model.ErrNotCovered
}

func (f FileInfo) issues(day model.Date, actual int) []Issue {
	var out []Issue
	if !f.Complete || actual == 0 && f.Declared == nil {
		out = append(out, Issue{Problem: IncompleteFile, Day: day})
	}
	if f.Declared != nil && *f.Declared != actual {
		out = append(out, Issue{Problem: CountMismatch, Day: day})
	}
	return out
}

func (raw SecurityCode) resolve(ctx context.Context, q CompositionRequest, day model.Date) (Identity, error) {
	when := raw.CodeDay
	if when == "" {
		when = day
	}
	if when > day || raw.Asset == "" || raw.Code == "" {
		return Identity{}, model.ErrInvalidRequest
	}
	c, err := q.Securities.Resolve(ctx, security.Query{
		Market: raw.Market, Venue: raw.Venue, Asset: raw.Asset, Day: when, AsOf: q.AsOf, Provider: raw.Provider, Code: raw.Code,
	})
	if err != nil {
		return Identity{}, err
	}
	return Identity{Raw: raw, ID: c.ID, Instrument: c.Instrument}, nil
}

// 一份文件内按稳定身份去重。冲突行全部隔离，不能取第一条或合并权重。
func mapRows(ctx context.Context, q CompositionRequest, day model.Date, rows []SecurityCode) ([]Identity, []Issue, error) {
	ids := make([]Identity, len(rows))
	counts := map[security.ID]int{}
	var issues []Issue
	for i, raw := range rows {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		id, err := raw.resolve(ctx, q, day)
		if err != nil {
			issues = append(issues, Issue{Problem: UnknownSecurity, Day: day, Row: i + 1, Security: raw})
			continue
		}
		ids[i] = id
		counts[id.ID]++
	}
	for i, id := range ids {
		if counts[id.ID] > 1 {
			issues = append(issues, Issue{Problem: DuplicateSecurity, Day: day, Row: i + 1, Security: id.Raw})
			ids[i] = Identity{}
		}
	}
	return ids, issues, ctx.Err()
}

func (s *MemberSet) apply(ctx context.Context, q CompositionRequest, f MemberFile, active map[security.ID]Member) error {
	day := f.Window.Dates.Start
	applied := AppliedFile{FileInfo: f.FileInfo.clone(), Window: f.Window, Kind: f.Kind, Temporary: f.Temporary, Rows: len(f.Rows)}
	if f.Kind == Changes {
		applied.Changes = slices.Clone(f.Rows)
	}
	s.Applied = append(s.Applied, applied)
	fileIssues := f.issues(day, len(f.Rows))
	s.Issues = append(s.Issues, fileIssues...)
	codes := make([]SecurityCode, len(f.Rows))
	for i, r := range f.Rows {
		codes[i] = r.Security
	}
	ids, issues, err := mapRows(ctx, q, day, codes)
	if err != nil {
		return err
	}
	s.Issues = append(s.Issues, issues...)

	// 变更截断可能漏掉任意剔除。不能继续声称原组合中未提到的证券仍然有效。
	uncertain := f.Kind == Changes && len(fileIssues) != 0
	for i, r := range f.Rows {
		if r.Action != Remove {
			continue
		}
		id := ids[i]
		if id.ID == "" {
			uncertain = true
			continue
		}
		if _, ok := active[id.ID]; !ok {
			s.Issues = append(s.Issues, Issue{Problem: AbsentRemoval, Day: day, Row: i + 1, Security: r.Security})
		}
		delete(active, id.ID)
	}
	if uncertain {
		clear(active)
		s.Issues = append(s.Issues, Issue{Problem: UncertainBase, Day: day})
	}
	for i, r := range f.Rows {
		id := ids[i]
		if id.ID == "" || r.Action == Remove {
			continue
		}
		if _, ok := active[id.ID]; ok {
			s.Issues = append(s.Issues, Issue{Problem: DuplicateSecurity, Day: day, Row: i + 1, Security: r.Security})
			continue
		}
		active[id.ID] = Member{Identity: id, Effective: day, Row: i + 1}
	}
	return nil
}

func (d *Directory) memberSet(ctx context.Context, q CompositionRequest) (MemberSet, error) {
	e, err := d.composition(q)
	if err != nil {
		return MemberSet{}, err
	}
	files, err := selectFiles(e.members, q)
	if err != nil {
		return MemberSet{}, err
	}
	s := MemberSet{Key: q.Key, Day: q.Day}
	active := map[security.ID]Member{}
	for _, file := range files {
		if err := s.apply(ctx, q, file, active); err != nil {
			return MemberSet{}, err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(active)) {
		m := active[key]
		if err := ctx.Err(); err != nil {
			return MemberSet{}, err
		}
		// 先按纳入当时的原码得到跨期身份，再取得查询日适用的代码。
		id, err := m.Identity.at(ctx, q, m.Effective)
		if err != nil {
			s.Issues = append(s.Issues, Issue{Problem: UnknownSecurity, Day: q.Day, Row: m.Row, Security: m.Raw})
			continue
		}
		m.Identity = id
		s.Members = append(s.Members, m)
	}
	return s, ctx.Err()
}

func (d *Directory) weightSet(ctx context.Context, q CompositionRequest) (WeightSet, error) {
	e, err := d.composition(q)
	if err != nil {
		return WeightSet{}, err
	}
	if len(e.weights) == 0 {
		return WeightSet{}, model.ErrNotCovered
	}
	var times []model.VersionTimes
	var versions []WeightFile
	for _, file := range e.weights {
		if file.Day != q.Day {
			continue
		}
		times = append(times, model.VersionTimes{Published: file.Evidence.Published})
		versions = append(versions, file)
	}
	if len(versions) == 0 {
		return WeightSet{}, ErrSnapshotOnly
	}
	chosen, err := model.LatestKnown(times, q.AsOf)
	if err != nil {
		return WeightSet{}, err
	}
	if chosen < 0 {
		return WeightSet{}, ErrNotPublished
	}
	f := versions[chosen]
	s := WeightSet{Key: q.Key, Day: q.Day, FileInfo: f.FileInfo.clone(), Denominator: f.Denominator, Rows: len(f.Rows), Issues: f.issues(q.Day, len(f.Rows))}
	codes := make([]SecurityCode, len(f.Rows))
	for i, r := range f.Rows {
		codes[i] = r.Security
	}
	ids, issues, err := mapRows(ctx, q, q.Day, codes)
	if err != nil {
		return WeightSet{}, err
	}
	s.Issues = append(s.Issues, issues...)
	for i, r := range f.Rows {
		if ids[i].ID == "" {
			continue
		}
		if r.Weight == nil || r.Weight.Number == nil {
			s.Issues = append(s.Issues, Issue{Problem: MissingWeight, Day: q.Day, Row: i + 1, Security: r.Security})
			continue
		}
		conversion, err := r.Weight.Convert(model.UnitRatio, nil)
		if err != nil || r.Weight.Unit != model.UnitPercent && r.Weight.Unit != model.UnitRatio {
			s.Issues = append(s.Issues, Issue{Problem: InvalidWeight, Day: q.Day, Row: i + 1, Security: r.Security})
			continue
		}
		id, err := ids[i].at(ctx, q, q.Day)
		if err != nil {
			s.Issues = append(s.Issues, Issue{Problem: UnknownSecurity, Day: q.Day, Row: i + 1, Security: r.Security})
			continue
		}
		s.Weights = append(s.Weights, Weight{Identity: id, Row: i + 1, Value: conversion})
	}
	return s, ctx.Err()
}

func unavailable[T any](meta model.Provenance, err error) (model.Result[T], error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, model.ErrInvalidRequest) {
		return model.Result[T]{}, err
	}
	if errors.Is(err, model.ErrVersionConflict) {
		return model.Result[T]{}, model.NewError(model.ErrData, err)
	}
	return model.Result[T]{Meta: meta, Completeness: model.NotCovered}, model.NewError(model.ErrNotCovered, err)
}

func report[T any](meta model.Provenance, object string, value T, issues []Issue, err error) (model.Result[T], error) {
	if err != nil {
		return unavailable[T](meta, err)
	}
	r := model.Result[T]{Meta: meta, Records: []model.Record[T]{{Value: value}}}
	for _, item := range issues {
		fail(&r, meta.Coverage.Dates.Start, object+"."+string(item.Problem), item.Problem)
	}
	return finish(r)
}

// Members 选择已知且有效的名单和变更，不从调样公告推算未披露的完整组合。
func (d *Directory) Members(ctx context.Context, q CompositionRequest) (model.Result[MemberSet], error) {
	s, err := d.memberSet(ctx, q)
	meta := d.meta(q.Key.Market, q.Day, q.Day)
	meta.Origin = model.OriginDerived
	return report(meta, "index.members", s, s.Issues, err)
}

// Weights 只选择指定日、截至 AsOf 已公开的权重文件。
func (d *Directory) Weights(ctx context.Context, q CompositionRequest) (model.Result[WeightSet], error) {
	s, err := d.weightSet(ctx, q)
	meta := d.meta(q.Key.Market, q.Day, q.Day)
	if err == nil {
		meta.Collected = copyOf(&s.Evidence.Collected)
	}
	return report(meta, "index.weights", s, s.Issues, err)
}

func (id Identity) at(ctx context.Context, q CompositionRequest, when model.Date) (Identity, error) {
	if id.Raw.CodeDay != "" {
		when = id.Raw.CodeDay
	}
	if when == q.Day {
		return id, nil
	}
	current, err := q.Securities.Resolve(ctx, security.Query{Market: id.Raw.Market, Asset: id.Raw.Asset, ID: id.ID, Day: q.Day, AsOf: q.AsOf})
	if err != nil {
		return Identity{}, err
	}
	id.Instrument = current.Instrument
	return id, nil
}
