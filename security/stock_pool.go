package security

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// HistoricalStock 保留当日身份、简称和上市阶段各自的依据。
// Identity 为空时稳定键仍有效。ShortName 为空表示缺失或冲突。
// NamePeriod 仅代表独立名称记录，未提供时可由同日可见的名录确认简称。
type HistoricalStock struct {
	Scope           Scope
	ID              ID
	Day             model.Date
	DirectorySource string
	Identity        *Candidate `json:",omitempty"`
	ShortName       string
	NamePeriod      *Period[string]  `json:",omitempty"`
	Listing         *Period[Listing] `json:",omitempty"`
	Listed          Decision
}

// StockPool 按指定场所、自然日和信息截止点还原上市范围，保留已排除与无法判断的证券。
// 历史和名录必须使用同一套稳定键。无须交易日历或个股停复牌资料，不能据此判断能否交易。
// 仅在名录明确声明当日完整、且上市证券的身份、简称和阶段有依据时才返回完整结果。
func (h *History) StockPool(ctx context.Context, d *Directory, s Scope, day model.Date, asOf time.Time) (model.Result[HistoricalStock], error) {
	var out model.Result[HistoricalStock]
	if h == nil || d == nil || s.Asset != model.AssetStock || model.ValidateMarketVenue(s.Market, s.Venue) != nil || day.Validate() != nil || asOf.IsZero() {
		return out, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, ok := d.batches[s]; !ok {
		return out, model.ErrUnsupported
	}
	cov := model.Coverage{Market: s.Market, Dates: &model.DateRange{Start: day, End: day}}
	out.Meta = h.meta(cov)
	out.Meta.Method, out.Meta.Origin = model.MethodCompute, model.OriginDerived
	batch, issue := d.selectSnapshot(s, day, asOf)
	rows, failures := stockIdentities(batch, h, s, day, asOf, cov)
	if batch == nil && issue == nil && len(rows) == 0 && len(failures) == 0 {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	if batch == nil || !batch.Complete {
		if issue == nil {
			issue = model.NewError(model.ErrNotCovered, nil)
		}
		out.Failures = append(out.Failures, model.Failure{Object: s.label(), Coverage: cov, Err: issue})
	}
	out.Failures = append(out.Failures, failures...)
	for _, id := range slices.Sorted(maps.Keys(rows)) {
		if err := ctx.Err(); err != nil {
			return model.Result[HistoricalStock]{}, err
		}
		v, issues := h.stockAt(d, batch, rows[id], HistoryQuery{Scope: s, ID: id, Day: day, AsOf: asOf}, cov)
		out.Failures = append(out.Failures, issues...)
		out.Records = append(out.Records, model.Record[HistoricalStock]{Value: v})
	}
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Failed
	}
	return out, out.Err()
}

// 当日名录可能已移除已退市证券。只补入有当时可见上市记录的稳定键，不暴露未来身份。
func stockIdentities(batch *Snapshot, h *History, s Scope, day model.Date, asOf time.Time, cov model.Coverage) (map[ID]*Entry, []model.Failure) {
	rows := make(map[ID]*Entry)
	if batch != nil {
		for i := range batch.Entries {
			e := &batch.Entries[i]
			if e.Dates.Contains(day) {
				rows[e.ID] = e
			}
		}
	}
	var failures []model.Failure
	if h != nil {
		for _, id := range slices.Sorted(maps.Keys(h.data[s])) {
			if rows[id] != nil {
				continue
			}
			if _, err := h.data[s][id].listings.at(day, asOf); err == nil {
				rows[id] = nil
			} else if !errors.Is(err, model.ErrNotCovered) {
				failures = append(failures, stockFailure(s.label(), cov, err))
			}
		}
	}
	return rows, failures
}

func listingDecision(stage Listing) Decision {
	switch stage {
	case "":
		return Decision{Undetermined, "listing"}
	case BeforeListing, Delisted:
		return Decision{Excluded, string(stage)}
	default:
		return Decision{Included, string(stage)}
	}
}

// StockAt 核对一个已知的稳定身份，沿用 StockPool 的上市阶段、名称及冲突规则。
// 仅查询一只证券，同日目录的其他证券是否齐全不影响该条目的确定性。
// 不以同码证券代查，已证实的退市状态在身份条目移除后仍可单独返回。
func (h *History) StockAt(ctx context.Context, d *Directory, q HistoryQuery) (model.Result[HistoricalStock], error) {
	var out model.Result[HistoricalStock]
	if _, err := q.describe(); err != nil || h == nil || d == nil || q.Scope.Asset != model.AssetStock {
		return out, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, ok := d.batches[q.Scope]; !ok {
		return out, model.ErrUnsupported
	}
	cov := model.Coverage{Market: q.Scope.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	out.Meta = h.meta(cov)
	out.Meta.Method, out.Meta.Origin = model.MethodCompute, model.OriginDerived
	batch, issue := d.selectSnapshot(q.Scope, q.Day, q.AsOf)
	var e *Entry
	if batch != nil {
		for i := range batch.Entries {
			row := &batch.Entries[i]
			if row.ID == q.ID && row.Dates.Contains(q.Day) {
				e = row
				break
			}
		}
	}
	v, failures := h.stockAt(d, batch, e, q, cov)
	if issue != nil {
		failures = append(failures, model.Failure{Object: "directory", Coverage: cov, Err: issue})
	}
	if v.Identity == nil && v.Listing == nil && v.NamePeriod == nil {
		out.Completeness = model.NotCovered
		for _, f := range failures {
			if !errors.Is(f.Err, model.ErrNotCovered) || errors.Is(f.Err, model.ErrTimeUncertain) {
				out.Completeness = model.Failed
				out.Failures = failures
				break
			}
		}
	} else {
		out.Records = []model.Record[HistoricalStock]{{Value: v}}
		out.Failures = failures
		out.Completeness = model.Complete
		if len(failures) > 0 {
			out.Completeness = model.Partial
		}
	}
	return out, out.Err()
}

func (h *History) stockAt(d *Directory, batch *Snapshot, e *Entry, q HistoryQuery, cov model.Coverage) (HistoricalStock, []model.Failure) {
	s, id, day, asOf := q.Scope, q.ID, q.Day, q.AsOf
	var failures []model.Failure
	v := HistoricalStock{Scope: s, ID: id, Day: day, DirectorySource: d.source}
	if e != nil {
		v.Identity = &Candidate{Entry: e.clone(), Published: clonePublication(batch.Published)}
		v.ShortName = e.ShortName
	}
	fail := func(field string, err error) {
		f := stockFailure(field, cov, err)
		if v.Identity != nil {
			f.Instrument = &v.Identity.Instrument
		}
		failures = append(failures, f)
	}
	listErr, nameErr := error(model.ErrNotCovered), error(model.ErrNotCovered)
	if series := h.data[s][id]; series != nil {
		v.Listing, listErr = series.listings.at(day, asOf)
		v.NamePeriod, nameErr = series.shortNames.at(day, asOf)
	}
	if listErr != nil {
		fail("listing", listErr)
		v.Listed = listingDecision("")
	} else {
		v.Listed = listingDecision(v.Listing.Value)
		if v.Listed.Status == Included && v.Identity == nil {
			fail("directory", model.ErrNotCovered)
		}
	}
	switch {
	case nameErr == nil:
		if v.ShortName != "" && v.ShortName != v.NamePeriod.Value {
			v.ShortName = ""
			fail("short_name", ErrHistoryConflict)
		} else {
			v.ShortName = v.NamePeriod.Value
		}
	case !errors.Is(nameErr, model.ErrNotCovered):
		v.ShortName = ""
		fail("short_name", nameErr)
	case v.Listed.Status == Included && v.ShortName == "":
		fail("short_name", model.ErrNotCovered)
	}

	return v, failures
}
