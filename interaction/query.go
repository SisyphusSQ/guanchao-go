package interaction

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Query 指定单一场所、渠道、提问日或接待日闭区间及可知截止点。
// Security 可留空。Institution 仅用于调研，匹配任一可见版本明确披露的机构编号。
// PageSize 是客户端每页的问题数或场次数，零表示整批。
type Query struct {
	Venue       model.Venue
	Source      string
	Dates       model.DateRange
	AsOf        time.Time
	Security    security.ID
	Institution string
	PageSize    int
}

func (q Query) valid(k Kind) bool {
	return supports(k, q.Venue) && metadata(q.Source, &q.Dates).Validate() == nil && !q.AsOf.IsZero() &&
		q.PageSize >= 0 && (k == Survey || q.Institution == "")
}

type view struct {
	q         Query
	directory *security.Directory
	failures  []model.Failure
	archives  []*Archive
}

func (v *view) fail(dates model.DateRange, err *model.QueryError) {
	v.failures = append(v.failures, model.Failure{Object: string(v.q.Venue), Coverage: model.Coverage{Market: model.MarketCN, Dates: &dates}, Err: err})
}

func (v *view) issue(day model.Date, err *model.QueryError) {
	v.fail(model.DateRange{Start: day, End: day}, err)
}

func (s Status) failure() *model.QueryError {
	switch s {
	case Denied:
		return model.NewError(model.ErrUnauthorized, nil)
	case Truncated:
		return model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
	case Partial:
		return model.NewError(model.ErrNotCovered, nil)
	}
	return nil
}

// 窗口按起日有序。单独报告中间缺失的日期，不能把空页当作完整的时间窗口。
func (idx *Index) selectView(ctx context.Context, q Query, k Kind) (view, error) {
	v := view{q: q, directory: idx.directory}
	if !q.valid(k) {
		return view{}, model.ErrInvalidRequest
	}
	next := q.Dates.Start
	for i := range idx.archives {
		if err := ctx.Err(); err != nil {
			return view{}, err
		}
		a := &idx.archives[i]
		if a.Kind != k || a.Venue != q.Venue || a.Source != q.Source || a.Dates.End < q.Dates.Start || a.Dates.Start > q.Dates.End {
			continue
		}
		d := model.DateRange{Start: max(a.Dates.Start, q.Dates.Start), End: min(a.Dates.End, q.Dates.End)}
		if next != "" && next < d.Start {
			end, _ := d.Start.AddDays(-1)
			v.fail(model.DateRange{Start: next, End: end}, model.NewError(model.ErrNotCovered, nil))
		}
		if d.End == q.Dates.End {
			next = ""
		} else if next != "" && d.End >= next {
			next, _ = d.End.AddDays(1)
		}
		if err := a.Status.failure(); err != nil {
			v.fail(d, err)
		} else if q.AsOf.After(a.Through) {
			v.fail(d, model.NewError(model.ErrNotCovered, nil))
		}
		if a.Status != Denied {
			v.archives = append(v.archives, a)
		}
	}
	if next != "" {
		v.fail(model.DateRange{Start: next, End: q.Dates.End}, model.NewError(model.ErrNotCovered, nil))
	}
	return v, nil
}

func (v *view) resolve(ctx context.Context, day model.Date, inst model.InstrumentID) (security.ID, error) {
	c, err := v.directory.Resolve(ctx, security.Query{Market: inst.Market, Venue: inst.Venue, Asset: inst.Asset, Code: inst.Code, Day: day, AsOf: v.q.AsOf})
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		v.issue(day, model.NewError(model.ErrNotCovered, err))
		return "", nil
	}
	if v.q.Security != "" && v.q.Security != c.ID {
		return "", nil
	}
	return c.ID, nil
}

type result[T interface{ Key() string }] struct {
	rows []model.Record[T]
	seen map[string]int
}

func (r *result[T]) add(row T) error {
	k := row.Key()
	if prev, ok := r.seen[k]; ok {
		if !reflect.DeepEqual(r.rows[prev].Value, row) {
			return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		return nil
	}
	if r.seen == nil {
		r.seen = make(map[string]int)
	}
	r.seen[k] = len(r.rows)
	r.rows = append(r.rows, model.Record[T]{Value: row})
	return nil
}

func (r *result[T]) finish(source string, v view, day func(T) model.Date) (model.Result[T], error) {
	slices.SortFunc(r.rows, func(a, b model.Record[T]) int {
		x, y := day(a.Value), day(b.Value)
		if x != y {
			return strings.Compare(string(y), string(x))
		}
		return strings.Compare(a.Value.Key(), b.Value.Key())
	})
	out := model.Result[T]{Records: r.rows, Meta: metadata(source, &v.q.Dates), Completeness: model.Complete, Failures: v.failures}
	if len(v.failures) > 0 {
		out.Completeness = model.Partial
		if len(v.archives) == 0 {
			out.Completeness = model.Failed
		}
	}
	return out, out.Err()
}
