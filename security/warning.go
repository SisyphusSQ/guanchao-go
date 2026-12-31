package security

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// WarningAction 是某类警示的正式变动或经核实的状态。申请、预告和简称不能作为依据。
type WarningAction string

const (
	WarningApplied   WarningAction = "applied"   // 新实施或叠加一项警示。
	WarningContinued WarningAction = "continued" // 有依据确认仍在实施。
	WarningRemoved   WarningAction = "removed"   // 撤销一项具体事项，须给出 Ground。
	WarningCleared   WarningAction = "cleared"   // 明确撤销该类全部警示。
	WarningAbsent    WarningAction = "absent"    // 明确确认该类没有警示。
)

// Warning 保留原报的身份、警示类别、事项和采集时刻，用 Period 记录生效区间和公告版本。
// Category 只接受 OtherWarning 或 DelistingWarning。Ground 非空时标识该类别内的一个事项。
// Reported 只填有权保存的原报状态短语或代码，公告编号填入 Period.Reference。
type Warning struct {
	ID         ID
	Instrument model.InstrumentID
	Category   Risk
	Ground     string `json:",omitempty"`
	Action     WarningAction
	Reported   string
	Collected  model.Instant
}

// WarningState 分开返回当日依据和此前结束的已知事件。两类状态分别以 nil 表示未知。
// 只有两类都已明确时才给出 Risk。Current 和 Past 均仅列截至查询时已公开的最新版本。
type WarningState struct {
	Scope     Scope
	ID        ID
	Day       model.Date
	Zone      string
	Other     *bool
	Delisting *bool
	Risk      Risk
	Current   []Period[Warning]
	Past      []Period[Warning]
}

type warningKey struct {
	scope    Scope
	id       ID
	category Risk
}

// WarningBook 按沪深北股票的稳定键独立保留两类获权警示资料，不连接远端。
type WarningBook struct {
	source string
	rows   map[warningKey]series[Warning]
}

// NewWarningBook 从同一来源的正式记录建立只读副本。每项事件的修订沿用原 Key。
// Dates 只覆盖可证明的区间，单日快照只填一天。不同事项可同时有效。
// 同一事件的同版依据仅取得时刻不同时，保留最早一次取得时刻。
func NewWarningBook(source string, records []Period[Warning]) (*WarningBook, error) {
	b := &WarningBook{source: source, rows: make(map[warningKey]series[Warning])}
	if len(records) == 0 || b.meta().Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	grouped := make(map[warningKey][]Period[Warning])
	for i, r := range records {
		v := r.Value
		if _, err := stockIdentity(v.Instrument); err != nil || strings.TrimSpace(string(v.ID)) == "" ||
			(v.Category != OtherWarning && v.Category != DelistingWarning) || strings.TrimSpace(r.Reference) == "" ||
			strings.TrimSpace(v.Reported) == "" || v.Collected.Time().IsZero() || v.Ground != strings.TrimSpace(v.Ground) {
			return nil, fmt.Errorf("warning %d: %w", i, model.ErrData)
		}
		s := Scope{Market: v.Instrument.Market, Venue: v.Instrument.Venue, Asset: v.Instrument.Asset}
		key := warningKey{s, v.ID, v.Category}
		grouped[key] = append(grouped[key], r)
	}
	for k, rows := range grouped {
		var history series[Warning]
		err := history.add(rows, func(v Warning, _ model.DateRange) bool {
			switch v.Action {
			case WarningApplied, WarningContinued:
				return true
			case WarningRemoved:
				return v.Ground != ""
			case WarningCleared, WarningAbsent:
				return v.Ground == ""
			default:
				return false
			}
		})
		if err != nil {
			return nil, err
		}
		for i, versions := range history {
			if len(versions) > 1 {
				history[i] = mergeWarningReceipts(versions)
			}
		}
		b.rows[k] = history
	}
	return b, nil
}

// 仅合并同一事件下的重复取件，不用采集先后来裁决不同公告或更正。
func mergeWarningReceipts(versions []Period[Warning]) []Period[Warning] {
	kept := versions[:0]
	for _, v := range versions {
		i := slices.IndexFunc(kept, func(saved Period[Warning]) bool {
			saved.Value.Collected = v.Value.Collected
			return reflect.DeepEqual(saved, v)
		})
		if i < 0 {
			kept = append(kept, v)
		} else if v.Value.Collected.Time().Before(kept[i].Value.Collected.Time()) {
			kept[i].Value.Collected = v.Value.Collected
		}
	}
	clear(versions[len(kept):])
	return kept
}

func (b *WarningBook) meta() model.Provenance {
	return model.Provenance{Source: b.source, Method: model.MethodCompute, Origin: model.OriginDerived,
		Coverage: model.Coverage{Market: model.MarketCN}, Precision: model.PrecisionDate}
}

// Lookup 查询指定业务日的两类警示及此前已结束的公开事件。AsOf 按公开时间选版，
// Collected 仍单独保留，不能充当公开时间。没有当日依据时不延用之前的状态。
func (b *WarningBook) Lookup(ctx context.Context, q HistoryQuery) (model.Result[WarningState], error) {
	r, err := b.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}

func (b *WarningBook) lookup(ctx context.Context, q HistoryQuery) (model.Result[WarningState], error) {
	var out model.Result[WarningState]
	if b == nil {
		return out, model.ErrInvalidRequest
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	if q.Scope.Asset != model.AssetStock || q.Scope.Market != model.MarketCN ||
		(q.Scope.Venue != model.VenueXSHG && q.Scope.Venue != model.VenueXSHE && q.Scope.Venue != model.VenueBJSE) {
		return out, model.ErrUnsupported
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	out.Meta = b.meta()
	out.Meta.Coverage.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	v := WarningState{ID: q.ID, Scope: q.Scope, Day: q.Day, Zone: "Asia/Shanghai"}
	today, err := model.DateAt(q.AsOf, v.Zone)
	if err != nil {
		return model.Result[WarningState]{}, err
	}
	if q.Day > today {
		out.Completeness = model.NotCovered
		return out, nil
	}
	onlyMissing := true
	fail := func(field string, err error) {
		onlyMissing = onlyMissing && err == model.ErrNotCovered
		out.Failures = append(out.Failures, stockFailure(field, out.Meta.Coverage, err))
	}
	for _, category := range []Risk{OtherWarning, DelistingWarning} {
		series := b.rows[warningKey{q.Scope, q.ID, category}]
		first := len(v.Current)
		uncertain := false
		for _, versions := range series {
			if err := ctx.Err(); err != nil {
				return model.Result[WarningState]{}, err
			}
			if !slices.ContainsFunc(versions, func(p Period[Warning]) bool { return p.Dates.Start <= q.Day }) {
				continue
			}
			selected, err := latestPeriod(versions, q.AsOf)
			if err != nil {
				if slices.ContainsFunc(versions, func(p Period[Warning]) bool { return p.Dates.Contains(q.Day) }) {
					uncertain = true
					fail(string(category), err)
				} else {
					fail("past", err)
				}
				continue
			}
			if selected == nil || selected.Dates.Start > q.Day {
				continue
			}
			if selected.Dates.End < q.Day {
				v.Past = append(v.Past, *selected)
			} else {
				v.Current = append(v.Current, *selected)
			}
		}
		if uncertain {
			continue
		}
		active, err := warningActive(v.Current[first:])
		if err != nil {
			fail(string(category), err)
			continue
		}
		if category == OtherWarning {
			v.Other = active
		} else {
			v.Delisting = active
		}
	}
	if len(v.Current)+len(v.Past) == 0 {
		out.Completeness = model.Failed
		if onlyMissing {
			out.Failures = nil
			out.Completeness = model.NotCovered
		}
		return out, nil
	}
	for _, p := range v.Current {
		if p.Value.Instrument != v.Current[0].Value.Instrument {
			v.Other, v.Delisting = nil, nil
			fail("identity", ErrHistoryConflict)
			break
		}
	}
	if v.Other != nil && v.Delisting != nil {
		switch {
		case *v.Other && *v.Delisting:
			v.Risk = BothWarnings
		case *v.Other:
			v.Risk = OtherWarning
		case *v.Delisting:
			v.Risk = DelistingWarning
		default:
			v.Risk = NoWarning
		}
	}
	less := func(a, b Period[Warning]) int {
		return cmp.Or(cmp.Compare(a.Dates.Start, b.Dates.Start), cmp.Compare(a.Value.Category, b.Value.Category), cmp.Compare(a.Key, b.Key))
	}
	slices.SortFunc(v.Current, less)
	slices.SortFunc(v.Past, less)
	out.Records = []model.Record[WarningState]{{Value: v}}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
	}
	return out, nil
}

func warningActive(rows []Period[Warning]) (*bool, error) {
	open := map[string]bool{}
	removed := map[string]bool{}
	for _, p := range rows {
		v := p.Value
		if v.Action == WarningApplied || v.Action == WarningContinued {
			open[v.Ground] = true
		} else {
			removed[v.Ground] = true
		}
	}
	for id := range open {
		if removed[""] || removed[id] {
			return nil, ErrHistoryConflict
		}
	}
	active := len(open) != 0
	if !active && !removed[""] {
		return nil, model.ErrNotCovered
	}
	return &active, nil
}
