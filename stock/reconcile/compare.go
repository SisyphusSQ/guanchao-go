package reconcile

import (
	"math"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh1"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
	"github.com/SisyphusSQ/guanchao-go/v2/tdx"
)

// 仅对已排除范围故障、缺失和冲突的一个交易日建立完整观测，保留外层批次原有状态。
func observations(e Entry, batch model.Provenance) guanchao.ComparisonInput {
	if e.Record.Meta != nil {
		batch = *e.Record.Meta
	}
	bar := e.Record.Value
	batch.Coverage.Dates = &model.DateRange{Start: bar.Date, End: bar.Date}
	c := guanchao.SourceContract{Definition: "stock.daily", Basis: string(bar.Basis), Fields: make(map[string]guanchao.FieldUnit)}
	out := model.Result[guanchao.Observation]{Meta: batch, Completeness: model.Complete}
	for i, f := range values(bar) {
		c.Fields[names[i]] = guanchao.FieldUnit{Unit: f.Normalized.Unit, Currency: f.Normalized.Currency}
		obs := guanchao.Observation{ID: bar.ID, Date: bar.Date, Field: names[i], Value: f.Source, Spec: f.Spec}
		out.Records = append(out.Records, model.Record[guanchao.Observation]{Value: obs})
	}
	return guanchao.ComparisonInput{Contract: c, Result: out}
}

func (r *Report) compare(d *Day) error {
	comparison, err := guanchao.Compare(observations(d.Online, r.Online.Meta), observations(d.File, r.File.Meta))
	if err != nil {
		return err
	}
	mismatch := make(map[string]bool)
	for _, diff := range comparison.Differences {
		if diff.Left == nil || diff.Right == nil || diff.Left.Normalized == nil || diff.Right.Normalized == nil || diff.MissingValue {
			return model.ErrInvalidResult
		}
		mismatch[diff.Left.Raw.Field] = diff.ValueMismatch
	}
	a, b := values(d.Online.Record.Value), values(d.File.Record.Value)
	var deltas [len(names)]model.Decimal
	if r.Snapshot {
		for i := range names {
			deltas[i], err = a[i].Normalized.Number.Sub(*b[i].Normalized.Number)
			if err != nil {
				return err
			}
		}
	}
	for i, name := range names {
		f := Field{Name: name, Online: a[i], File: b[i]}
		if r.Snapshot {
			f.Delta = &deltas[i]
		}
		f.Converted = a[i].Source.Unit != a[i].Normalized.Unit || b[i].Source.Unit != b[i].Normalized.Unit
		if f.Converted {
			r.Converted++
		}
		switch {
		case !mismatch[name]:
			f.Verdict = Equal
			r.Equal++
		case r.Layout == tdx.AShareDay32LE && name == "amount" && reproduces(*a[i].Normalized.Number, d.Records[0].Raw.AmountBits):
			f.Verdict = Binary32
			r.Binary32++
		case r.Snapshot && i < 4 && d.File.Version == sh1.Version(table.XLSX, d.Date) && excelPrice(*a[i].Normalized.Number, *b[i].Normalized.Number):
			f.Verdict = Excel64
			r.Excel64++
		default:
			f.Verdict = Different
			r.Different++
		}
		d.Fields = append(d.Fields, f)
	}
	return nil
}

func reproduces(online model.Decimal, bits uint32) bool {
	// 从精确有理数直接就近舍入到 binary32，禁止经过 float64 产生二次舍入。
	rounded, _ := online.Rat().Float32()
	return math.Float32bits(rounded) == bits
}
