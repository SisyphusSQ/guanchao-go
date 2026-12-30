package disclosure

import (
	"context"
	"slices"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/content"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
)

// StockNotice 保留目标证券上的发布及同一查询范围内有确切版本关系的其他证券。
// Related 不含自身。标题、公司名或日期相同，不构成关联。
type StockNotice struct {
	Item
	Related []security.ID
}

type noticeVersion struct {
	id        content.ID
	event     Event
	canonical bool
}

func noticeVersions(it Item) []noticeVersion {
	var keys []noticeVersion
	if it.Trusted {
		keys = append(keys, noticeVersion{it.ID, it.Event, true})
	}
	for _, r := range it.Sources {
		keys = append(keys, noticeVersion{r.Origin.ID, it.Event, false})
	}
	return keys
}

// StockNotices 从同窗公告目录按证券稳定身份回查。必须指定 q.Security。
// 在查询范围逐日核对证券名录，在各披露日解析历史代码，并沿用 AsOf、分类等条件。
// 其他证券须有相同发布动作和同一已核跨源版本，或同一渠道版本。各证券保留独立条目。
// 覆盖缺口也可能影响关联范围，调用方须同时检查结果和错误。
func (idx *Index) StockNotices(ctx context.Context, q Query) (model.Result[StockNotice], error) {
	if q.Security == "" || idx == nil || idx.directory == nil {
		return model.Result[StockNotice]{}, model.ErrInvalidRequest
	}
	requested := q.Security
	q.Security = ""
	all, err := idx.Notices(ctx, q)
	if err != nil && all.Completeness != model.Partial {
		return model.Result[StockNotice]{}, err
	}
	out := model.Result[StockNotice]{Meta: all.Meta, Completeness: all.Completeness, Failures: all.Failures}
	gap := func(day model.Date, object string, kind model.ErrorKind, err error) {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Object: object, Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}}, Err: model.NewError(kind, err)})
	}
	// 即使目录没有任何公告，证券名录在该日缺失也不能据此证明该券无公告。
	for day := q.Dates.Start; ; day, _ = day.AddDays(1) {
		if err := ctx.Err(); err != nil {
			return model.Result[StockNotice]{}, err
		}
		_, err := idx.directory.Resolve(ctx, security.Query{Market: model.MarketCN, Venue: q.Venue, Asset: model.AssetStock, Day: day, AsOf: q.AsOf, ID: requested})
		if err != nil {
			gap(day, "security", model.ErrNotCovered, err)
		}
		if day == q.Dates.End {
			break
		}
	}
	links := make(map[noticeVersion][]int)
	for i, rec := range all.Records {
		if err := ctx.Err(); err != nil {
			return model.Result[StockNotice]{}, err
		}
		item := rec.Value
		if item.Security == requested {
			continue
		}
		for _, k := range noticeVersions(item) {
			links[k] = append(links[k], i)
		}
	}
	for _, rec := range all.Records {
		if rec.Value.Security != requested {
			continue
		}
		row := StockNotice{Item: rec.Value}
		for _, k := range noticeVersions(rec.Value) {
			for _, i := range links[k] {
				other := all.Records[i].Value
				if row.Trusted && other.Trusted && row.ID != other.ID {
					gap(row.Day, "relation", model.ErrData, guanchao.ErrKeyConflict)
					continue
				}
				row.Related = append(row.Related, other.Security)
			}
		}
		slices.Sort(row.Related)
		row.Related = slices.Compact(row.Related)
		out.Records = append(out.Records, model.Record[StockNotice]{Value: row, Meta: rec.Meta})
	}
	return out, out.Err()
}
