package flow

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/revision"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Frequency 是资料的实际粒度。分钟增量和日内累计快照不能互换。
type Frequency string

const (
	PerMinute Frequency = "minute"
	Snapshot  Frequency = "snapshot"
	Daily     Frequency = "day"
	Monthly   Frequency = "month"
	Quarterly Frequency = "quarter"
	Yearly    Frequency = "year"
)

// FlowPoint 记录交易日或报告截止日。分钟增量填区间起点，快照填实际截止时刻。
// 日及更长周期 At 留零。相同绝对时刻按同一键处理。
type FlowPoint struct {
	Date model.Date
	At   time.Time
}

func (p FlowPoint) key() FlowPoint {
	p.At = p.At.UTC()
	return p
}

func comparePoint(a, b FlowPoint) int {
	if n := cmp.Compare(a.Date, b.Date); n != 0 {
		return n
	}
	return a.At.Compare(b.At)
}

func (p FlowPoint) valid(f Frequency, zone string) bool {
	if p.Date.Validate() != nil {
		return false
	}
	if f == PerMinute || f == Snapshot {
		date, err := model.DateAt(p.At, zone)
		return !p.At.IsZero() && err == nil && date == p.Date && (f == Snapshot || p.At.Equal(p.At.Truncate(time.Minute)))
	}
	if !p.At.IsZero() {
		return false
	}
	if f == Daily {
		return true
	}
	d, _ := time.Parse(time.DateOnly, string(p.Date))
	if d.AddDate(0, 0, 1).Day() != 1 {
		return false
	}
	return f == Monthly || f == Quarterly && d.Month()%3 == 0 || f == Yearly && d.Month() == 12
}

// EvidenceKind 区分正式披露、独立获权的原始观测和供应商估算。
// 保存过公开页面仍是公开披露，不能标成独立观测。
type EvidenceKind string

const (
	Official    EvidenceKind = "official"
	Observation EvidenceKind = "observation"
	Estimate    EvidenceKind = "estimate"
)

// FlowEvidence 记录本版实际公开或独立获权观测的可知时间。
// Publisher、Reference 为可回查的原发布者和资料编号。
type FlowEvidence struct {
	Publisher, Reference string
	Version, Replaces    string
	Published            model.Publication
}

func (e FlowEvidence) clone() FlowEvidence {
	e.Published.At = copyOf(e.Published.At)
	return e
}

func (e FlowEvidence) check(point FlowPoint, f Frequency, zone string) error {
	if !label.MatchString(e.Version) || e.Replaces != "" && !label.MatchString(e.Replaces) ||
		strings.TrimSpace(e.Publisher) == "" || strings.TrimSpace(e.Reference) == "" {
		return model.ErrData
	}
	pub := e.Published
	if pub.At == nil {
		if pub.Zone != "Asia/Shanghai" && pub.Zone != "Asia/Hong_Kong" || pub.Day < point.Date {
			return model.ErrInvalidTime
		}
		return nil
	}
	cutoff := point.At
	if f == PerMinute {
		cutoff = cutoff.Add(time.Minute)
	}
	day, err := model.DateAt(pub.At.Time(), zone)
	if err != nil || day < point.Date || !cutoff.IsZero() && pub.At.Time().Before(cutoff) {
		return model.ErrInvalidTime
	}
	return nil
}

var (
	ErrFlowConflict = errors.New("conflicting flow observations")
	ErrFlowPending  = errors.New("flow observation not yet published")
	ErrFlowMethod   = errors.New("incompatible or unknown order flow definition")
	ErrFlowSchedule = errors.New("incomplete flow schedule")
	ErrConnectField = errors.New("field or frequency outside published stock connect coverage")
)

// FlowGap 定位缺失、暂停、未披露、时间不明或冲突的观察点。
type FlowGap struct {
	Point FlowPoint
	Err   *model.QueryError
}

// Observations 保留可见原始出处、实际覆盖与预期缺口。ScheduleKnown 为假时不能用行数证明完整。
type Observations[T any] struct {
	Result        model.Result[T]
	Expected      int
	ScheduleKnown bool
	Gaps          []FlowGap
}

func (o *Observations[T]) gap(p FlowPoint, err error) {
	kind := model.ErrData
	if errors.Is(err, model.ErrNotCovered) || errors.Is(err, ErrFlowPending) || errors.Is(err, ErrFlowSchedule) ||
		errors.Is(err, ErrConnectField) || errors.Is(err, model.ErrTimeUncertain) {
		kind = model.ErrNotCovered
	}
	o.Gaps = append(o.Gaps, FlowGap{Point: p, Err: model.NewError(kind, err)})
}

func (o *Observations[T]) finish() error {
	r := &o.Result
	if len(o.Gaps) > 0 {
		slices.SortStableFunc(o.Gaps, func(a, b FlowGap) int { return comparePoint(a.Point, b.Point) })
		if len(r.Records) == 0 && !slices.ContainsFunc(o.Gaps, func(g FlowGap) bool { return g.Err.Kind != model.ErrNotCovered }) {
			r.Completeness = model.NotCovered
			var causes []error
			for _, gap := range o.Gaps {
				causes = append(causes, gap.Err)
			}
			return errors.Join(causes...)
		}
		for _, g := range o.Gaps {
			dates := dayRange(g.Point.Date)
			r.Failures = append(r.Failures, model.Failure{Object: "flow", Coverage: model.Coverage{Market: r.Meta.Coverage.Market, Dates: &dates}, Err: g.Err})
		}
		r.Completeness = model.Partial
		if len(r.Records) == 0 {
			r.Completeness = model.Failed
		}
	} else if len(r.Records) == 0 && r.Completeness == model.Complete && !o.ScheduleKnown {
		r.Completeness = model.NotCovered
	}
	return r.Err()
}

type timedFlow interface {
	observation() (FlowPoint, FlowEvidence)
}

// selectObservations 统一处理每个时点的版本，不给缺页或版本冲突的观察点补值。
func selectObservations[T timedFlow, R any](ctx context.Context, raw model.Result[T], asOf time.Time, output *Observations[R],
	matches func(T) bool, normalize func(T) (R, error)) error {
	out := &output.Result
	out.Meta, out.Completeness, out.Failures = raw.Meta, raw.Completeness, slices.Clone(raw.Failures)
	if out.Meta.Collected != nil && out.Meta.Collected.Time().After(asOf) {
		out.Meta.Collected = nil
	}
	if raw.Completeness != model.Complete || raw.Meta.Origin != model.OriginRaw {
		return model.ErrProtocol
	}
	groups := make(map[FlowPoint][]model.Record[T])
	var keys []FlowPoint
	for _, record := range raw.Records {
		if err := ctx.Err(); err != nil {
			return err
		}
		p, _ := record.Value.observation()
		meta := out.Meta
		if record.Meta != nil {
			meta = *record.Meta
		}
		if !matches(record.Value) || meta.Origin != model.OriginRaw || meta.Coverage.Dates == nil || !meta.Coverage.Dates.Contains(p.Date) {
			return model.ErrProtocol
		}
		if meta.Collected != nil && meta.Collected.Time().After(asOf) {
			meta.Collected = nil
		}
		record.Meta = &meta
		k := p.key()
		if len(groups[k]) == 0 {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], record)
	}
	slices.SortFunc(keys, comparePoint)
	for _, k := range keys {
		group := groups[k]
		items := group[:0]
		seen := make(map[string]int)
		for _, r := range group {
			_, ev := r.Value.observation()
			if i, ok := seen[ev.Version]; ok && reflect.DeepEqual(items[i].Value, r.Value) {
				continue
			}
			seen[ev.Version] = len(items)
			items = append(items, r)
		}
		order, err := revision.Order(items, asOf, "", ErrFlowConflict, func(r model.Record[T]) (string, string, model.Publication) {
			_, ev := r.Value.observation()
			return ev.Version, ev.Replaces, ev.Published
		})
		if err != nil {
			output.gap(k, err)
			continue
		}
		if len(order) == 0 {
			output.gap(k, ErrFlowPending)
			continue
		}
		chosen := items[order[len(order)-1]]
		row, err := normalize(chosen.Value)
		if err != nil {
			output.gap(k, err)
			continue
		}
		out.Records = append(out.Records, model.Record[R]{Value: row, Meta: chosen.Meta})
	}
	return nil
}
