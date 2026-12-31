// Package finance 按实际披露选择调用方自有的财报版本，保留不同期间、范围和币种。
package finance

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Scope 区分合并与母公司财务报表。
type Scope string

const (
	Consolidated Scope = "consolidated" // 合并报表。
	Parent       Scope = "parent"       // 母公司报表。
)

// Kind 是财务报表种类。业绩快报和预告不属于三表。
type Kind string

const (
	BalanceSheet      Kind = "balance"   // 资产负债表。
	IncomeStatement   Kind = "income"    // 利润表。
	CashFlowStatement Kind = "cash_flow" // 现金流量表。
)

// ReportKey 表示同一会计范围的报告。Period 是报告所涉会计期间，含首尾。
// Standard 由调用方明确标识会计准则及需隔离的口径，例如 CAS-2024。
type ReportKey struct {
	ID       model.InstrumentID
	Period   model.DateRange
	Scope    Scope
	Currency model.Currency
	Standard string
}

// Validate 检查证券、会计期间和报告口径，不替调用方判断准则适用性。
func (k ReportKey) Validate() error {
	if err := k.ID.Validate(); err != nil {
		return err
	}
	if err := k.Period.Validate(); err != nil {
		return err
	}
	if k.Scope != Consolidated && k.Scope != Parent || strings.TrimSpace(k.Standard) == "" {
		return model.ErrInvalidRequest
	}
	return k.Currency.Validate()
}

func (k ReportKey) scope() guanchao.Scope {
	return guanchao.Scope{Market: k.ID.Market, Venue: k.ID.Venue, Asset: k.ID.Asset, Granularity: "report", Dates: &k.Period}
}

func (k Kind) valid() bool {
	return k == BalanceSheet || k == IncomeStatement || k == CashFlowStatement
}

// Filing 标识一张报表的一次正式披露。Published 是本版的实际公开时间。
// Replaces 为所更正版本的标识，初版留空。Reference 是可公开的公告或来源版本定位。
// Collected 可包含多次取得同一披露的时间，不参与选择。
type Filing struct {
	Report    ReportKey
	Kind      Kind
	Version   string
	Replaces  string `json:",omitempty"`
	Reference string
	Published model.Publication
	Collected []model.Instant `json:",omitempty"`
}

// FilingQuery 只选择一个报告范围和表种。AsOf 与 Latest 必须二选一。
// Version 非空时按指定版回查，仍受可知时点限制。
type FilingQuery struct {
	Report  ReportKey
	Kind    Kind
	AsOf    time.Time
	Latest  bool
	Version string
}

func (q FilingQuery) describe() (guanchao.Scope, error) {
	if !q.Kind.valid() || q.AsOf.IsZero() != q.Latest {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if err := q.Report.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return q.Report.scope(), nil
}

// Index 只读保存报表的披露依据，可并发查询。
type Index struct {
	source string
	rows   map[seriesKey][]Filing
}

type seriesKey struct {
	report ReportKey
	kind   Kind
}

func (f Filing) clone() Filing {
	if f.Published.At != nil {
		at := *f.Published.At
		f.Published.At = &at
	}
	f.Collected = slices.Clone(f.Collected)
	return f
}

func sameEdition(a, b Filing) bool {
	if a.Version != b.Version || a.Reference != b.Reference || a.Replaces != b.Replaces {
		return false
	}
	p, q := a.Published, b.Published
	if p.At != nil && q.At != nil {
		return p.At.String() == q.At.String() && p.Day == q.Day && p.Zone == q.Zone
	}
	return p == q
}

// NewIndex 从显式传入的版本建索引。保留披露时间缺失的记录，查询时报告证据不足。
// 内容或出处不一致的同版记录不合并，也不按下载先后覆盖。
func NewIndex(source string, filings []Filing) (*Index, error) {
	if len(filings) == 0 {
		return nil, model.ErrInvalidRequest
	}
	index := &Index{source: source, rows: make(map[seriesKey][]Filing)}
	for i, f := range filings {
		if err := index.add(f); err != nil {
			return nil, fmt.Errorf("filing %d: %w", i, err)
		}
	}
	for _, rows := range index.rows {
		for i := range rows {
			slices.SortFunc(rows[i].Collected, func(a, b model.Instant) int {
				return cmp.Or(a.Time().Compare(b.Time()), cmp.Compare(a.String(), b.String()))
			})
		}
	}
	return index, nil
}

func (idx *Index) add(f Filing) error {
	if err := f.Report.Validate(); err != nil {
		return err
	}
	if err := origin(idx.source, f.Report).Validate(); err != nil {
		return err
	}
	if !f.Kind.valid() || strings.TrimSpace(f.Version) == "" || strings.TrimSpace(f.Reference) == "" || f.Version == f.Replaces {
		return model.ErrData
	}
	for _, t := range f.Collected {
		if t.String() == "" {
			return model.ErrInvalidTime
		}
	}
	key := seriesKey{f.Report, f.Kind}
	rows := idx.rows[key]
	for i, r := range rows {
		if sameEdition(f, r) {
			rows[i].Collected = append(r.Collected, f.Collected...)
			return nil
		}
	}
	idx.rows[key] = append(rows, f.clone())
	return nil
}

func origin(source string, k ReportKey) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: k.ID.Market, Dates: &k.Period}}
}

// Lookup 返回当前范围内首个可见版本之前的完整空集、未覆盖，或一条可确认的披露。
// 有字段冲突或时间证据不足时保留所涉证券、表种及期间。
func (idx *Index) Lookup(ctx context.Context, q FilingQuery) (model.Result[Filing], error) {
	if err := ctx.Err(); err != nil {
		return model.Result[Filing]{}, err
	}
	if _, err := q.describe(); err != nil {
		return model.Result[Filing]{}, model.NewError(model.ErrInvalidRequest, err)
	}
	result := idx.lookup(q)
	return result, result.Err()
}

func (idx *Index) lookup(q FilingQuery) model.Result[Filing] {
	r := model.Result[Filing]{Meta: origin(idx.source, q.Report), Completeness: model.Complete}
	rows := idx.rows[seriesKey{q.Report, q.Kind}]
	f, err := selectEdition(q, rows)
	switch {
	case errors.Is(err, model.ErrNotCovered):
		r.Completeness = model.NotCovered
	case err != nil:
		kind := model.ErrData
		if errors.Is(err, model.ErrTimeUncertain) {
			kind = model.ErrNotCovered
		}
		r.Completeness = model.Failed
		r.Failures = []model.Failure{{Instrument: &q.Report.ID, Object: string(q.Kind), Coverage: r.Meta.Coverage, Err: model.NewError(kind, err)}}
	case f != nil:
		r.Records = []model.Record[Filing]{{Value: *f}}
	}
	return r
}
