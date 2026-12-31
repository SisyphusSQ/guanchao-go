package research

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Query 对一个目录按发布日闭区间及可知时点检索。可选条件取交集。
// Party 的非空字段须在同一主体上精确匹配。证券和行业筛选分别限对应的报告种类。
type Query struct {
	Catalog     Catalog
	Dates       model.DateRange
	AsOf        time.Time
	Security    security.ID
	Industry    IndustryID
	Institution Party
	Analyst     Party
	Type        string
	ID          content.ID
	PageSize    int
}

func (q Query) valid() bool {
	return q.Catalog.valid() && q.Dates.Validate() == nil && !q.AsOf.IsZero() && q.PageSize >= 0 &&
		(q.Security == "" || q.Catalog.Kind == Stock) && (q.Industry == (IndustryID{}) || q.Catalog.Kind == Industry && q.Industry.valid(q.Catalog.Market)) &&
		(q.ID == (content.ID{}) || q.ID.Namespace == q.Catalog.Source && q.ID.Validate() == nil)
}

// Item 是一个可见版本。Securities 按 Stocks 顺序保留跨期证券身份，空项表示未确认。
type Item struct {
	Catalog Catalog
	Report
	Securities []security.ID
}

// Ref 返回同一份索引中可定位的报告身份。
func (i Item) Ref() Ref { return Ref{Market: i.Catalog.Market, Kind: i.Catalog.Kind, ID: i.Origin.ID} }

// Key 返回可供 Stream 和 QueryBatch 使用的版本键。
func (i Item) Key() string {
	data, _ := json.Marshal(i.Ref())
	return string(data)
}

func (idx *Index) item(ctx context.Context, c Catalog, r Report, asOf time.Time) (Item, error) {
	row := Item{Catalog: c, Report: r}
	row.Origin = r.Origin.Clone()
	row.Analysts = slices.Clone(r.Analysts)
	row.Stocks = slices.Clone(r.Stocks)
	row.Industries = slices.Clone(r.Industries)
	var cause error
	for _, inst := range r.Stocks {
		mapped, err := idx.directory.Resolve(ctx, security.Query{Market: inst.Market, Venue: inst.Venue, Asset: inst.Asset, Code: inst.Code, Day: r.Day, AsOf: asOf})
		if err != nil {
			cause = err
		}
		row.Securities = append(row.Securities, mapped.ID)
	}
	return row, cause
}

// Resolve 精确定位一份报告，用于结构化资料的引用。没有可见证据时不返回未来版本。
// 点查成功只证明该条的存在和关联，不证明整段日期内的目录完整。
func (idx *Index) Resolve(ctx context.Context, ref Ref, asOf time.Time) (Item, error) {
	if err := ctx.Err(); err != nil {
		return Item{}, err
	}
	c := Catalog{Source: ref.ID.Namespace, Market: ref.Market, Kind: ref.Kind}
	if !c.valid() || ref.ID.Validate() != nil || asOf.IsZero() {
		return Item{}, model.ErrInvalidRequest
	}
	r, found := idx.reports[ref]
	if !found {
		return Item{}, model.ErrNotCovered
	}
	if visible, err := r.Origin.VisibleAt(asOf); !visible {
		return Item{}, model.NewError(model.ErrNotCovered, err)
	}
	return idx.item(ctx, c, r, asOf)
}

// 先判断能否排除，再报告尚缺的条件。姓名相同不产生额外的身份关联。
func partyMatches(want, got Party) (possible, known bool) {
	if want.ID != "" && got.ID != "" && want.ID != got.ID || want.Name != "" && got.Name != "" && want.Name != got.Name {
		return false, true
	}
	return true, (want.ID == "" || got.ID != "") && (want.Name == "" || got.Name != "")
}

func (q Query) matches(r Report) (possible, known bool) {
	if q.ID != (content.ID{}) && r.Origin.ID != q.ID || q.Industry != (IndustryID{}) && !slices.Contains(r.Industries, q.Industry) ||
		q.Type != "" && r.Type != "" && q.Type != r.Type {
		return false, true
	}
	possible, known = partyMatches(q.Institution, r.Institution)
	known = known && (q.Type == "" || r.Type != "")
	if !possible || q.Analyst == (Party{}) {
		return possible, known
	}
	missing := len(r.Analysts) == 0
	for _, a := range r.Analysts {
		match, certain := partyMatches(q.Analyst, a)
		if match && certain {
			return true, known
		}
		if !certain {
			missing = true
		}
	}
	return missing, false
}

// Search 在本地检索所有匹配的报告。
// 一份报告缺少筛选所需字段时不纳入命中，同时报告覆盖缺口。
func (idx *Index) Search(ctx context.Context, q Query) (model.Result[Item], error) {
	if !q.valid() {
		return model.Result[Item]{}, model.ErrInvalidRequest
	}
	out := model.Result[Item]{Meta: metadata(idx.source, q.Catalog.Market, &q.Dates), Completeness: model.Complete}
	fail := func(d model.DateRange, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: q.Catalog.Source, Coverage: model.Coverage{Market: q.Catalog.Market, Dates: &d}, Err: model.NewError(kind, cause)})
	}
	next := q.Dates.Start
	available := false
	for _, a := range idx.archives {
		if err := ctx.Err(); err != nil {
			return model.Result[Item]{}, err
		}
		if a.Catalog != q.Catalog || a.Dates.Start > q.Dates.End || a.Dates.End < q.Dates.Start {
			continue
		}
		span := model.DateRange{Start: max(a.Dates.Start, q.Dates.Start), End: min(a.Dates.End, q.Dates.End)}
		if next != "" && next < span.Start {
			end, _ := span.Start.AddDays(-1)
			fail(model.DateRange{Start: next, End: end}, model.ErrNotCovered, nil)
		}
		if span.End == q.Dates.End {
			next = ""
		} else if next != "" && span.End >= next {
			next, _ = span.End.AddDays(1)
		}
		if a.Status == Denied {
			fail(span, model.ErrUnauthorized, nil)
			continue
		}
		available = true
		if a.Status == Truncated {
			fail(span, model.ErrNotCovered, guanchao.ErrTruncated)
		} else if a.Status != Complete || q.AsOf.After(a.Through) {
			fail(span, model.ErrNotCovered, nil)
		}
		for _, r := range a.Rows {
			if err := ctx.Err(); err != nil {
				return model.Result[Item]{}, err
			}
			if !q.Dates.Contains(r.Day) {
				continue
			}
			possible, known := q.matches(r)
			if !possible {
				continue
			}
			visible, timing := r.Origin.VisibleAt(q.AsOf)
			if !visible && timing == nil {
				continue
			}
			day := model.DateRange{Start: r.Day, End: r.Day}
			item, err := idx.item(ctx, a.Catalog, r, q.AsOf)
			if err != nil {
				if ctx.Err() != nil {
					return model.Result[Item]{}, ctx.Err()
				}
				fail(day, model.ErrNotCovered, err)
			}
			if q.Security != "" && !slices.Contains(item.Securities, q.Security) {
				continue
			}
			if !known || timing != nil {
				fail(day, model.ErrNotCovered, timing)
				continue
			}
			out.Records = append(out.Records, model.Record[Item]{Value: item})
		}
	}
	if next != "" {
		fail(model.DateRange{Start: next, End: q.Dates.End}, model.ErrNotCovered, nil)
	}
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if !available {
			out.Completeness = model.Failed
		}
	}
	slices.SortFunc(out.Records, func(a, b model.Record[Item]) int {
		if a.Value.Day != b.Value.Day {
			return strings.Compare(string(b.Value.Day), string(a.Value.Day))
		}
		return strings.Compare(a.Value.Key(), b.Value.Key())
	})
	return out, out.Err()
}
