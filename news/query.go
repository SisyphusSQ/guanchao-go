package news

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Query 按单个频道及各版本的公开时间检索，Times 是左闭右开区间。
// AsOf 同时约束版本公开、补发和证券身份。BroadcastDates 只在节目目录中可选。
// PageSize 控制客户端分页及增量页大小，零取整批。
type Query struct {
	Feed           Feed
	Times          model.TimeRange
	AsOf           time.Time
	Security       security.ID
	BroadcastDates *model.DateRange
	PageSize       int
	PolicyFilter   PolicyFilter `json:",omitzero"`
}

func (q Query) valid() bool {
	return q.Feed.valid() && q.Times.Validate() == nil && !q.Times.Start.Equal(q.Times.End) && !q.AsOf.IsZero() &&
		(q.Feed.Kind == Policy || q.PolicyFilter == (PolicyFilter{})) &&
		q.PageSize >= 0 && (q.BroadcastDates == nil || q.Feed.Kind == Program && q.BroadcastDates.Validate() == nil)
}

// Item 是一个频道里的一次独立发布。Securities 与 Links 顺序相同，空标识表示映射失败。
type Item struct {
	Feed Feed
	Entry
	Securities []security.ID
}

// Key 区分来源、频道、语言、内容编号与版本，不以标题或秒级时间去重。
func (i Item) Key() string { return entryKey(i.Feed, i.Origin.ID) }

func market(k Kind) model.Market {
	if k == Flash {
		return "GLOBAL"
	}
	return model.MarketCN
}

func metadata(source string, k Kind, span *model.TimeRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodFile, Origin: model.OriginDerived, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: market(k), Times: span}}
}

func clonePublication(p model.Publication) model.Publication {
	if p.At != nil {
		at := *p.At
		p.At = &at
	}
	return p
}

func (r Entry) clone() Entry {
	r.Origin = r.Origin.Clone()
	r.FirstPublished = clonePublication(r.FirstPublished)
	if r.BackfilledAt != nil {
		at := *r.BackfilledAt
		r.BackfilledAt = &at
	}
	if r.Regulation != nil {
		v := *r.Regulation
		r.Regulation = &v
	}
	r.Links = slices.Clone(r.Links)
	return r
}

func (q Query) includes(r Entry) (bool, error) {
	if q.BroadcastDates != nil && !q.BroadcastDates.Contains(r.BroadcastDay) || r.BackfilledAt != nil && r.BackfilledAt.Time().After(q.AsOf) {
		return false, nil
	}
	w, ok := window(r.Origin.Published)
	if !ok {
		return false, model.ErrTimeUncertain
	}
	if !w.End.After(q.Times.Start) || !w.Start.Before(q.Times.End) || w.Start.After(q.AsOf) {
		return false, nil
	}
	if w.Start.Before(q.Times.Start) || w.End.After(q.Times.End) {
		return false, model.ErrTimeUncertain
	}
	return r.Origin.VisibleAt(q.AsOf)
}

func (s Status) failure() *model.QueryError {
	switch s {
	case Denied:
		return model.NewError(model.ErrUnauthorized, nil)
	case Interrupted:
		return model.NewError(model.ErrTransport, nil)
	case Truncated:
		return model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
	case Partial:
		return model.NewError(model.ErrNotCovered, nil)
	}
	return nil
}

// Lookup 对当前自备文件做整批查询。缺少窗口、时间证据或权限时，已知记录和错误同时返回。
func (idx *Index) Lookup(ctx context.Context, q Query) (model.Result[Item], error) {
	if !q.valid() {
		return model.Result[Item]{}, model.ErrInvalidRequest
	}
	out := model.Result[Item]{Meta: metadata(idx.source, q.Feed.Kind, &q.Times), Completeness: model.Complete}
	fail := func(span model.TimeRange, err *model.QueryError) {
		out.Failures = append(out.Failures, model.Failure{Object: q.Feed.Source, Coverage: model.Coverage{Market: market(q.Feed.Kind), Times: &span}, Err: err})
	}
	// 相邻或重叠的归档按时间并集核对，窗口内没有记录不代表无覆盖。
	next := q.Times.Start
	available := false
	for _, a := range idx.archives {
		if err := ctx.Err(); err != nil {
			return model.Result[Item]{}, err
		}
		if a.Feed != q.Feed || !a.Times.End.After(q.Times.Start) || !a.Times.Start.Before(q.Times.End) {
			continue
		}
		span := a.Times
		if span.Start.Before(q.Times.Start) {
			span.Start = q.Times.Start
		}
		if span.End.After(q.Times.End) {
			span.End = q.Times.End
		}
		if next.Before(span.Start) {
			fail(model.TimeRange{Start: next, End: span.Start}, model.NewError(model.ErrNotCovered, nil))
		}
		if next.Before(span.End) {
			next = span.End
		}
		if a.shortfall {
			fail(span, Truncated.failure())
			if a.Status == Interrupted {
				fail(span, Interrupted.failure())
			}
		} else if err := a.Status.failure(); err != nil {
			fail(span, err)
		} else if q.AsOf.After(a.Through) {
			fail(span, model.NewError(model.ErrNotCovered, nil))
		}
		if a.Status != Denied && (a.Status != Interrupted || len(a.Rows) > 0) {
			available = true
		}
		// 证券映射失败按本档案的公开时间窗口报告，不能沿用上一窗口的空身份。
		ids := make(map[Link]security.ID)
		for _, r := range a.Rows {
			if err := ctx.Err(); err != nil {
				return model.Result[Item]{}, err
			}
			ok, timing := q.includes(r)
			if !ok && timing == nil {
				continue
			}
			var numberErr error
			if r.Regulation != nil {
				match, err := q.PolicyFilter.includes(*r.Regulation)
				numberErr = err
				if !match && err == nil {
					continue
				}
			}
			item := Item{Feed: a.Feed}
			for _, link := range r.Links {
				id, found := ids[link]
				if !found {
					inst := link.Instrument
					c, err := idx.directory.Resolve(ctx, security.Query{Market: inst.Market, Venue: inst.Venue, Asset: inst.Asset, Code: inst.Code, Day: link.Day, AsOf: q.AsOf})
					if err != nil {
						if ctx.Err() != nil {
							return model.Result[Item]{}, ctx.Err()
						}
						fail(span, model.NewError(model.ErrNotCovered, err))
					} else {
						id = c.ID
					}
					ids[link] = id
				}
				item.Securities = append(item.Securities, id)
			}
			if q.Security != "" && !slices.Contains(item.Securities, q.Security) {
				continue
			}
			if timing != nil {
				fail(span, model.NewError(model.ErrNotCovered, timing))
				continue
			}
			if numberErr != nil {
				fail(span, model.NewError(model.ErrNotCovered, numberErr))
				continue
			}
			item.Entry = r.clone()
			out.Records = append(out.Records, model.Record[Item]{Value: item})
		}
	}
	if next.Before(q.Times.End) {
		fail(model.TimeRange{Start: next, End: q.Times.End}, model.NewError(model.ErrNotCovered, nil))
	}
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if !available {
			out.Completeness = model.Failed
		}
	}
	slices.SortFunc(out.Records, func(a, b model.Record[Item]) int {
		x, _ := window(a.Value.Origin.Published)
		y, _ := window(b.Value.Origin.Published)
		if cmp := y.Start.Compare(x.Start); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Value.Key(), b.Value.Key())
	})
	return out, out.Err()
}
