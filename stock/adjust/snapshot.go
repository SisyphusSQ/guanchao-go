package adjust

import (
	"reflect"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// SnapshotQuery 指定当前累计因子文件内要逐日核对的报价日。
// Expected 非空、升序且无重复，不从日历或文件缺行推断停牌。
type SnapshotQuery struct {
	ID       model.InstrumentID
	Expected []model.Date
}

// Dates 返回查询覆盖的首末日期，区间内仅核实所列报价日。
func (q SnapshotQuery) Dates() (model.DateRange, error) {
	if len(q.Expected) == 0 {
		return model.DateRange{}, model.ErrInvalidRequest
	}
	for i, d := range q.Expected {
		if d.Validate() != nil || i > 0 && d <= q.Expected[i-1] {
			return model.DateRange{}, model.ErrInvalidRequest
		}
	}
	return model.DateRange{Start: q.Expected[0], End: q.Expected[len(q.Expected)-1]}, nil
}

func (q SnapshotQuery) scope() (guanchao.Scope, error) {
	dates, err := q.Dates()
	if err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &dates}, validateID(q.ID)
}

var snapshotEndpoint = guanchao.NewEndpoint[SnapshotQuery, Factor]("stock.factor_snapshot", SnapshotQuery.scope)

// SnapshotEndpoint 读取单证券当前累计因子快照。无公开时间证据时 Published 为空，
// 取得时刻见结果 Meta.Collected。不能将当下版本用于历史可知性回放。
func SnapshotEndpoint() *guanchao.Endpoint[SnapshotQuery, Factor] { e := *snapshotEndpoint; return &e }

// copySnapshot 检查一个原始快照，拒绝混入不同版本、来源或证券的记录。
// 只接受逐日失败，避免把结构性问题当作某一天的缺报。
func copySnapshot(raw model.Result[Factor], q Query) (model.Result[Factor], error) {
	if err := raw.Validate(); err != nil {
		return model.Result[Factor]{}, err
	}
	if raw.Completeness != model.Complete && raw.Completeness != model.Partial {
		return model.Result[Factor]{}, raw.Err()
	}
	p := raw.Meta
	if p.Origin != model.OriginRaw || p.Coverage.Market != q.ID.Market || p.Coverage.Dates == nil || *p.Coverage.Dates != q.Dates || p.Collected == nil || p.Collected.Time().After(q.AsOf) {
		return model.Result[Factor]{}, model.ErrInvalidResult
	}
	out := model.Result[Factor]{Meta: provenance(p), Completeness: raw.Completeness}
	seen := make(map[model.Date]bool)
	var version string
	for _, r := range raw.Records {
		f := r.Value
		if r.Meta != nil && !reflect.DeepEqual(*r.Meta, p) || f.ID != q.ID || f.Date.Validate() != nil || !q.Dates.Contains(f.Date) || f.Reference == "" {
			return model.Result[Factor]{}, model.ErrInvalidResult
		}
		if err := quoteDate(f.Date, model.Publication{At: p.Collected}); err != nil {
			return model.Result[Factor]{}, err
		}
		if seen[f.Date] || version != "" && version != f.Version {
			return model.Result[Factor]{}, ErrFactorConflict
		}
		if f.Version == "" {
			return model.Result[Factor]{}, ErrFactorBasis
		}
		if f.Published != (model.Publication{}) {
			if visible, err := f.Published.VisibleAt(q.AsOf); err != nil || !visible {
				return model.Result[Factor]{}, model.ErrTimeUncertain
			}
		}
		seen[f.Date] = true
		version = f.Version
		out.Records = append(out.Records, model.Record[Factor]{Value: f.clone()})
	}
	out.Failures = slices.Clone(raw.Failures)
	for i := range out.Failures {
		f := &out.Failures[i]
		d := f.Coverage.Dates
		if f.Instrument == nil || *f.Instrument != q.ID || f.Coverage.Market != q.ID.Market || d == nil || d.Start != d.End || !q.Dates.Contains(d.Start) || seen[d.Start] {
			return model.Result[Factor]{}, model.ErrInvalidResult
		}
		f.Coverage.Dates = copyOf(d)
		f.Err = copyOf(f.Err)
		f.Instrument = copyOf(f.Instrument)
	}
	return out, nil
}
