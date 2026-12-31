package guanchao

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Observation 是从一条业务记录提取的单字段原值。Date 和 At 只能填一个，
// 使用来源的业务日或绝对时刻。Spec 记录该证券在该时点适用的数量规格。
type Observation struct {
	ID    model.InstrumentID
	Date  model.Date `json:",omitempty"`
	At    *model.Instant
	Field string
	Value model.Value
	Spec  *model.QuantitySpec
}

// ComparisonInput 显式指定一组独立来源的观测及口径。
// 从切换结果提取观测时，把对应的 Attempts 一同传入。
type ComparisonInput struct {
	Contract SourceContract
	Result   model.Result[Observation]
	Attempts []SourceAttempt
}

// ComparedSource 保留一侧的整批出处和选源轨迹。
type ComparedSource struct {
	Meta     model.Provenance
	Attempts []SourceAttempt
}

// ComparedValue 同时保留观测原文、有效出处与归一结果。
// Normalized 为 nil 表示币种或量纲不兼容、规格不足或无法精确换算。
type ComparedValue struct {
	Raw        Observation
	Meta       model.Provenance
	Normalized *model.Value
}

// Difference 是一个证券、业务时间和字段下的差异。缺行一侧为 nil。
// OutsideCoverage 区分覆盖外和区间内缺行。MissingValue 表示行存在但字段缺数。
// UnitMismatch 也记录同值不同单位及规格。只有两侧都有精确归一数值才判断 ValueMismatch。
type Difference struct {
	Left, Right     *ComparedValue
	OutsideCoverage bool
	MissingValue    bool
	UnitMismatch    bool
	ValueMismatch   bool
}

// Comparison 保存双方出处、共同目标口径和差异。Matched 只统计没有任何差异的键。
type Comparison struct {
	Left, Right ComparedSource
	Contract    SourceContract
	Matched     int
	Differences []Difference
}

type observationKey struct {
	id    string
	date  model.Date
	at    time.Time
	field string
}

func (k observationKey) covered(c model.Coverage) bool {
	if k.date != "" {
		return c.Dates != nil && c.Dates.Contains(k.date)
	}
	return c.Times != nil && c.Times.Contains(k.at)
}

func (o Observation) key() (observationKey, error) {
	id, err := o.ID.MarshalText()
	if err != nil || (o.At == nil) == (o.Date == "") {
		return observationKey{}, model.ErrData
	}
	key := observationKey{id: string(id), date: o.Date, field: o.Field}
	if o.At != nil {
		if o.At.String() == "" {
			return observationKey{}, model.ErrData
		}
		// 使用绝对时刻建键，双方原始偏移和精度仍在 Raw.At 中。
		key.at = o.At.Time().UTC()
	} else if o.Date.Validate() != nil {
		return observationKey{}, model.ErrData
	}
	return key, nil
}

func (o Observation) normalize(target FieldUnit, meta model.Provenance) *ComparedValue {
	if o.At != nil {
		at := *o.At
		o.At = &at
	}
	if o.Spec != nil {
		spec := *o.Spec
		o.Spec = &spec
	}
	value := &ComparedValue{Raw: o, Meta: meta}
	if o.Value.Currency == target.Currency {
		if converted, err := o.Value.Convert(target.Unit, o.Spec); err == nil {
			value.Raw.Value = converted.Source
			value.Normalized = &converted.Normalized
			return value
		}
	}
	if o.Value.Number != nil {
		n := *o.Value.Number
		value.Raw.Value.Number = &n
	}
	return value
}

func (in ComparisonInput) index() (map[observationKey]*ComparedValue, error) {
	if err := in.Result.Err(); err != nil {
		return nil, err
	}
	batch := in.Result.Meta
	if len(in.Attempts) > 0 {
		last := in.Attempts[len(in.Attempts)-1]
		if last.Source != batch.Source || last.Method != batch.Method || last.Rejected != "" || last.Err != nil {
			return nil, model.ErrInvalidResult
		}
	}
	values := make(map[observationKey]*ComparedValue, len(in.Result.Records))
	for _, record := range in.Result.Records {
		meta := batch
		if record.Meta != nil {
			meta = *record.Meta
			if meta.Source != batch.Source || meta.Method != batch.Method || !covers(batch.Coverage, meta.Coverage) {
				return nil, model.ErrInvalidResult
			}
		}
		o := record.Value
		key, err := o.key()
		target, known := in.Contract.Fields[o.Field]
		if err != nil || !known || o.ID.Market != meta.Coverage.Market || !key.covered(meta.Coverage) ||
			values[key] != nil || o.Value.Validate() != nil {
			return nil, model.ErrData
		}
		values[key] = o.normalize(target, meta)
	}
	return values, nil
}

func sameSpec(left, right *model.QuantitySpec) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.Per == right.Per && left.Unit == right.Unit && left.Multiplier.Cmp(right.Multiplier) == 0
}

func (d *Difference) evaluate() bool {
	l, r := d.Left, d.Right
	d.MissingValue = (l != nil && l.Raw.Value.Number == nil) || (r != nil && r.Raw.Value.Number == nil)
	if l == nil || r == nil {
		return true
	}
	d.UnitMismatch = l.Raw.Value.Unit != r.Raw.Value.Unit || l.Raw.Value.Currency != r.Raw.Value.Currency ||
		!sameSpec(l.Raw.Spec, r.Raw.Spec) || l.Normalized == nil || r.Normalized == nil
	if !d.MissingValue && l.Normalized != nil && r.Normalized != nil {
		d.ValueMismatch = l.Normalized.Number.Cmp(*r.Normalized.Number) != 0
	}
	return d.MissingValue || d.UnitMismatch || d.ValueMismatch
}

// Compare 按证券、业务日或绝对时刻、字段对齐两个完整结果。
// 拒绝口径不一致、重复键或混源输入。只报告差异，不回填缺行或推断交易日。
func Compare(left, right ComparisonInput) (Comparison, error) {
	a, b := left.Result.Meta.Coverage, right.Result.Meta.Coverage
	if left.Contract.mismatch(right.Contract) != "" || a.Market != b.Market ||
		!((a.Dates != nil && b.Dates != nil) || (a.Times != nil && b.Times != nil)) {
		return Comparison{}, model.ErrInvalidRequest
	}
	l, err := left.index()
	if err != nil {
		return Comparison{}, err
	}
	r, err := right.index()
	if err != nil {
		return Comparison{}, err
	}
	report := Comparison{
		Left:     ComparedSource{Meta: left.Result.Meta, Attempts: slices.Clone(left.Attempts)},
		Right:    ComparedSource{Meta: right.Result.Meta, Attempts: slices.Clone(right.Attempts)},
		Contract: left.Contract,
	}
	report.Contract.Fields = maps.Clone(left.Contract.Fields)
	keys := slices.Collect(maps.Keys(l))
	for key := range r {
		if l[key] == nil {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(a, b observationKey) int {
		return cmp.Or(cmp.Compare(a.id, b.id), cmp.Compare(a.date, b.date), a.at.Compare(b.at), cmp.Compare(a.field, b.field))
	})
	for _, key := range keys {
		diff := Difference{Left: l[key], Right: r[key], OutsideCoverage: !key.covered(a) || !key.covered(b)}
		if diff.evaluate() {
			report.Differences = append(report.Differences, diff)
		} else {
			report.Matched++
		}
	}
	return report, nil
}
