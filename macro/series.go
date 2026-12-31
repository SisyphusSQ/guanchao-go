package macro

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (f Frequency) months() int {
	switch f {
	case Monthly:
		return 1
	case Quarterly:
		return 3
	case Annual:
		return 12
	}
	return 0
}

func (f Frequency) end(day model.Date) bool {
	t, err := time.Parse(time.DateOnly, string(day))
	return err == nil && t.Year() > 0 && int(t.Month())%f.months() == 0 && t.AddDate(0, 0, 1).Day() == 1
}

func (s *sequence) add(r Release) error {
	if !s.Ends.Contains(r.End) || !s.Frequency.end(r.End) {
		return ErrFrequency
	}
	if r.Version == "" || r.Reference == "" || r.Version == r.Replaces {
		return ErrRevision
	}
	if err := r.Value.Validate(); err != nil {
		return err
	}
	if r.Value.Unit != s.Unit || r.Value.Currency != s.Currency {
		return model.ErrUnitMismatch
	}
	if s.Archive == Vintages || r.Published != (model.Publication{}) {
		if r.Published.Day != "" && r.Published.Zone != s.Zone {
			return model.ErrInvalidTime
		}
		if _, err := model.LatestPublished([]model.VersionTimes{{Published: r.Published}}); err != nil {
			return err
		}
	}
	s.byEnd[r.End] = append(s.byEnd[r.End], r.clone())
	return nil
}

// order 校验显式的前序关系。不同观察期之间不得互相替换。
func order(rows []Release, archive Archive) ([]Release, error) {
	if len(rows) == 1 && rows[0].Replaces == "" {
		return rows, nil
	}
	after := make(map[string]Release, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		if old, dup := after[r.Replaces]; dup && reflect.DeepEqual(old, r) {
			continue
		}
		if _, dup := after[r.Replaces]; dup || seen[r.Version] {
			return nil, model.ErrVersionConflict
		}
		after[r.Replaces] = r
		seen[r.Version] = true
	}
	if archive == LatestOnly && len(after) != 1 {
		return nil, ErrRevision
	}
	chain := make([]Release, 0, len(after))
	prev := ""
	for len(chain) < len(after) {
		r, ok := after[prev]
		if !ok {
			return nil, ErrRevision
		}
		if prev != "" {
			newest, err := model.LatestPublished([]model.VersionTimes{{Published: chain[len(chain)-1].Published}, {Published: r.Published}})
			if err != nil {
				return nil, err
			}
			if newest != 1 {
				return nil, ErrRevision
			}
		}
		chain = append(chain, r)
		prev = r.Version
	}
	return chain, nil
}

// Query 按观察期末日期的闭区间查询。AsOf 与 Latest 必须且只能指定一项。
type Query struct {
	Key
	Ends   model.DateRange
	AsOf   time.Time
	Latest bool
}

func (q Query) valid() bool {
	return q.Key.valid() && q.Ends.Validate() == nil && q.AsOf.IsZero() == q.Latest
}

// Observation 保留来源单位、当时可见的选定版本及按披露次序列出的旧版。
// 缺期通过 Result.Failures 报告，明示的空值则保留原行和失败项。
type Observation struct {
	Definition Definition
	Period     model.DateRange
	Selected   Release
	Earlier    []Release
}

func (q Query) period(end time.Time) model.DateRange {
	y, m, _ := end.Date()
	start := time.Date(y, m-time.Month(q.Frequency.months())+1, 1, 0, 0, 0, 0, time.UTC)
	switch q.Basis {
	case YearToDate:
		start = time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
	case AtEnd:
		start = end
	}
	return model.DateRange{Start: model.Date(start.Format(time.DateOnly)), End: model.Date(end.Format(time.DateOnly))}
}

func (s sequence) at(q Query, period model.DateRange) (Observation, error) {
	if !s.Ends.Contains(period.End) {
		return Observation{}, model.ErrNotCovered
	}
	rows := s.byEnd[period.End]
	if len(rows) == 0 {
		return Observation{}, ErrPeriod
	}
	if !q.Latest {
		if s.Archive == LatestOnly {
			return Observation{}, ErrArchive
		}
		times := make([]model.VersionTimes, len(rows))
		for i, r := range rows {
			times[i].Published = r.Published
		}
		n, err := model.LatestKnown(times, q.AsOf)
		if err != nil {
			return Observation{}, err
		}
		if n < 0 {
			return Observation{}, ErrUnpublished
		}
		rows = rows[:n+1]
	}
	o := Observation{Definition: s.Definition, Period: period, Selected: rows[len(rows)-1].clone()}
	for _, r := range rows[:len(rows)-1] {
		o.Earlier = append(o.Earlier, r.clone())
	}
	if o.Selected.Value.Number == nil {
		return o, ErrMissingValue
	}
	return o, nil
}

func (c *Catalog) meta(market model.Market, ends model.DateRange) model.Provenance {
	return model.Provenance{Source: c.source, Method: c.method, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: market, Dates: &ends}}
}

func (c *Catalog) lookup(ctx context.Context, q Query) (model.Result[Observation], error) {
	var out model.Result[Observation]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if !q.valid() {
		return out, model.ErrInvalidRequest
	}
	out.Meta = c.meta(q.Market, q.Ends)
	fail := func(ends model.DateRange, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: "macro.series", Coverage: model.Coverage{Market: q.Market, Dates: &ends}, Err: model.NewError(kind, cause)})
	}
	seq, ok := c.data[q.Key]
	if !ok {
		reason := ErrUnknownSeries
		for _, k := range c.keys {
			if k.Frequency == q.Frequency {
				continue
			}
			k.Frequency = q.Frequency
			if k == q.Key {
				reason = ErrFrequency
				break
			}
		}
		fail(q.Ends, model.ErrUnsupported, reason)
	} else {
		// 每次从月初计算期末，避免 31 日加一个月跳过二月。
		start, _ := time.Parse(time.DateOnly, string(q.Ends.Start))
		last, _ := time.Parse(time.DateOnly, string(q.Ends.End))
		months := q.Frequency.months()
		firstMonth := time.Month((int(start.Month())-1)/months*months + 1)
		for base := time.Date(start.Year(), firstMonth, 1, 0, 0, 0, 0, time.UTC); ; base = base.AddDate(0, months, 0) {
			if err := ctx.Err(); err != nil {
				return model.Result[Observation]{}, err
			}
			end := base.AddDate(0, months, -1)
			if end.After(last) {
				break
			}
			period := q.period(end)
			row, err := seq.at(q, period)
			if err == nil || errors.Is(err, ErrMissingValue) {
				out.Records = append(out.Records, model.Record[Observation]{Value: row})
			}
			if err != nil {
				fail(model.DateRange{Start: period.End, End: period.End}, model.ErrNotCovered, err)
			}
		}
	}
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Failed
	}
	return out, nil
}

// Lookup 读取一个确切口径的序列。没有符合条件的期末日时返回成功空集。
func (c *Catalog) Lookup(ctx context.Context, q Query) (model.Result[Observation], error) {
	r, err := c.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}
