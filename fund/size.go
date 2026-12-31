package fund

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Size 按原报分别表示份额数量与规模金额。缺值须用明确的单位和缺失标记。
type Size struct {
	Shares, Assets model.Value
}

// SizeReport 是已核对产品或份额身份的一版规模报告。产品合计须列出全部 Covers，
// 单份额只填 Share。Channel 为空仅表示已确认的全部渠道。
// Basis 是两期一致的资产统计口径，例如资产净值；不能仅凭数值相近认定。
// ComparableSince 为有依据可直接比较的连续区间起始日，合并、折算或统计范围
// 改变后重记，未知留空。Reference 指向该版及上述判断依据。
type SizeReport struct {
	Source, Reference, Version string
	Market                     model.Market
	Product                    ProductID
	Share                      ShareID
	Covers                     []ShareID
	Channel                    Channel
	Basis                      string
	Day                        model.Date
	ComparableSince            model.Date `json:",omitempty"`
	Published                  model.Publication
	Revised                    *model.Publication `json:",omitempty"`
	Size
}

// SizeChange 是期末减期初的余额差额。Shares 单位为份，Assets 为币种主单位。
// 两者都不能用于表示净申购金额。
type SizeChange struct {
	Product                    ProductID
	Share                      ShareID
	Covers                     []ShareID
	Channel                    Channel
	Basis                      string
	Period                     model.DateRange
	FromReference, ToReference string
	FromVersion, ToVersion     string
	Currency                   model.Currency
	Shares, Assets             *model.Decimal
}

var (
	// ErrSizeScope 表示两期范围不一致或没有延续证据。
	ErrSizeScope = errors.New("fund: size reports lack comparable scope")
	// ErrMissingSize 表示所需的份额数量或规模未报。
	ErrMissingSize = errors.New("fund: missing size balance")
)

func (r SizeReport) visibleScope(asOf time.Time) ([]ShareID, error) {
	if r.Market != model.MarketCN || r.Day.Validate() != nil || strings.TrimSpace(string(r.Product)) == "" ||
		strings.TrimSpace(r.Reference) == "" || strings.TrimSpace(r.Version) == "" || strings.TrimSpace(r.Basis) == "" ||
		r.Channel != "" && r.Channel != Exchange && r.Channel != OffExchange {
		return nil, model.ErrInvalidRequest
	}
	t := model.VersionTimes{Published: r.Published, Revised: r.Revised}
	visible, err := t.VisibleAt(asOf)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, NotPublished
	}
	span, err := r.Published.DatesIn("Asia/Shanghai")
	if err != nil || span.End < r.Day {
		return nil, model.ErrInvalidTime
	}
	if span.Start < r.Day {
		return nil, model.ErrTimeUncertain
	}
	if r.ComparableSince != "" && (r.ComparableSince.Validate() != nil || r.ComparableSince > r.Day) {
		return nil, ErrSizeScope
	}
	if r.Share != "" {
		if len(r.Covers) > 0 || strings.TrimSpace(string(r.Share)) == "" {
			return nil, ErrSizeScope
		}
		return nil, nil
	}
	if len(r.Covers) == 0 {
		return nil, ErrSizeScope
	}
	set := slices.Clone(r.Covers)
	slices.Sort(set)
	for i, id := range set {
		if strings.TrimSpace(string(id)) == "" || i > 0 && id == set[i-1] {
			return nil, ErrSizeScope
		}
	}
	return set, nil
}

// CompareSize 比较两份由调用方按截止时刻选定的可见原报。后期须有从前期起的可比证据。
// 缺少一列不影响另一列，两期币种不同不换汇。覆盖期为两个余额日的闭区间。
func CompareSize(before, after SizeReport, asOf time.Time) (model.Result[SizeChange], error) {
	var out model.Result[SizeChange]
	period := model.DateRange{Start: before.Day, End: after.Day}
	meta := model.Provenance{Source: before.Source, Origin: model.OriginDerived, Method: model.MethodCompute, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: before.Market, Dates: &period}}
	if asOf.IsZero() || before.Day >= after.Day || meta.Validate() != nil {
		return out, model.ErrInvalidRequest
	}
	left, err := before.visibleScope(asOf)
	if err != nil {
		return out, err
	}
	right, err := after.visibleScope(asOf)
	if err != nil {
		return out, err
	}
	if before.Source != after.Source || before.Product != after.Product || before.Share != after.Share || before.Channel != after.Channel ||
		before.Basis != after.Basis || !slices.Equal(left, right) || after.ComparableSince == "" || after.ComparableSince > before.Day {
		return out, ErrSizeScope
	}
	out.Meta = meta
	v := SizeChange{Product: before.Product, Share: before.Share, Covers: left, Channel: before.Channel, Basis: before.Basis, Period: period,
		FromReference: before.Reference, ToReference: after.Reference, FromVersion: before.Version, ToVersion: after.Version}
	diff := func(label string, start, end model.Value, unit model.Unit) *model.Decimal {
		n, err := sizeDifference(start, end, unit)
		if err == nil {
			return &n
		}
		kind := model.ErrData
		if errors.Is(err, ErrMissingSize) {
			kind = model.ErrNotCovered
		}
		out.Failures = append(out.Failures, model.Failure{Object: label, Coverage: meta.Coverage, Err: model.NewError(kind, err)})
		return nil
	}
	v.Shares = diff("shares", before.Shares, after.Shares, model.UnitFundShare)
	v.Assets = diff("assets", before.Assets, after.Assets, model.UnitCurrency)
	if v.Assets != nil {
		v.Currency = after.Assets.Currency
	}
	if v.Shares == nil && v.Assets == nil {
		if errors.Is(out.Failures[0].Err, ErrMissingSize) && errors.Is(out.Failures[1].Err, ErrMissingSize) {
			return model.Result[SizeChange]{Meta: meta, Completeness: model.NotCovered}, model.NewError(model.ErrNotCovered, ErrMissingSize)
		}
		out.Completeness = model.Failed
		return out, out.Err()
	}
	out.Records = []model.Record[SizeChange]{{Value: v}}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
	}
	return out, out.Err()
}

func sizeDifference(before, after model.Value, unit model.Unit) (model.Decimal, error) {
	if before.Currency != after.Currency {
		return model.Decimal{}, model.ErrInvalidCurrency
	}
	values := [2]*model.Decimal{}
	for i, v := range []model.Value{before, after} {
		c, err := v.Convert(unit, nil)
		if err != nil {
			return model.Decimal{}, err
		}
		if c.Normalized.Number != nil && c.Normalized.Number.Sign() < 0 {
			return model.Decimal{}, model.ErrInvalidValue
		}
		values[i] = c.Normalized.Number
	}
	if values[0] == nil || values[1] == nil {
		return model.Decimal{}, ErrMissingSize
	}
	return values[1].Sub(*values[0])
}
