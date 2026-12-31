package fundseries

import (
	"fmt"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Position 描述一期持仓中的原始身份和待核实数值。
// 一份请求固定一个产品和一个来源日期，按报告期末及证券原码区分多行。
type Position struct {
	Period     model.Date
	Area, Code string
	Numbers    []*model.Decimal
}

// Positions 只用于未声明完整披露范围和比例倍率的单日持仓产品。
// 重复键保留供核对，不合并、不按取得顺序去重。
func Positions[T any](out *model.Result[T], describe func(T) Position) {
	if len(out.Records) == 0 {
		return
	}
	gap := func(label string, kind model.ErrorKind, why error) {
		out.Failures = append(out.Failures, model.Failure{Object: label, Coverage: out.Meta.Coverage, Err: model.NewError(kind, why)})
	}
	gap("disclosure.scope", model.ErrNotCovered, nil)
	gap("disclosure.units", model.ErrNotCovered, model.ErrUnitMismatch)
	today, _ := model.DateAt(out.Meta.Collected.Time(), "Asia/Shanghai")
	if out.Meta.Coverage.Dates.End > today {
		gap("disclosure.date", model.ErrData, model.ErrInvalidTime)
	}
	type key struct {
		period     model.Date
		area, code string
	}
	seen := map[key]bool{}
	for i, row := range out.Records {
		p := describe(row.Value)
		label := fmt.Sprintf("position.%d", i+1)
		k := key{p.Period, p.Area, p.Code}
		if seen[k] {
			gap(label, model.ErrData, model.ErrVersionConflict)
		}
		seen[k] = true
		missing, negative := false, false
		for _, v := range p.Numbers {
			if v == nil {
				missing = true
			} else if v.Sign() < 0 {
				negative = true
			}
		}
		if missing {
			gap(label+".missing", model.ErrNotCovered, nil)
		}
		if negative {
			gap(label+".negative", model.ErrData, model.ErrInvalidValue)
		}
	}
	out.Completeness = model.Partial
}
