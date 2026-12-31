// Package fundseries 核对境内基金按日披露序列。只比较调用者指定的日期，不推断披露日历。
package fundseries

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Range 要求非空、有序且不重复的日期，返回来源查询用的首尾闭区间。
func Range(days []model.Date) (model.DateRange, error) {
	if len(days) == 0 {
		return model.DateRange{}, model.ErrInvalidRequest
	}
	for i, day := range days {
		if day.Validate() != nil || i > 0 && day <= days[i-1] {
			return model.DateRange{}, model.ErrInvalidRequest
		}
	}
	return model.DateRange{Start: days[0], End: days[len(days)-1]}, nil
}

// Select 把区间原报按指定顺序映射到精确日期。同日多行保留并提示版本不明，不擅自挑选。
func Select[T any](out *model.Result[T], days []model.Date, missing error, check func(T, model.Date) (model.Date, error)) {
	if len(out.Records) == 0 {
		return
	}
	got := make(map[model.Date][]model.Record[T], len(days))
	for _, d := range days {
		got[d] = nil
	}
	fail := func(cov model.Coverage, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: "date", Coverage: cov, Err: model.NewError(kind, cause)})
	}
	found := false
	today, _ := model.DateAt(out.Meta.Collected.Time(), "Asia/Shanghai")
	for _, row := range out.Records {
		d, err := check(row.Value, today)
		if !out.Meta.Coverage.Dates.Contains(d) || d > today {
			fail(out.Meta.Coverage, model.ErrData, model.ErrInvalidTime)
			continue
		}
		if _, ok := got[d]; !ok {
			continue
		}
		found = true
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: d, End: d}
		row.Meta = &meta
		got[d] = append(got[d], row)
		if err != nil {
			kind := model.ErrData
			if errors.Is(err, missing) || errors.Is(err, model.ErrTimeUncertain) || errors.Is(err, model.ErrUnitMismatch) {
				kind = model.ErrNotCovered
			}
			fail(meta.Coverage, kind, err)
		}
	}
	out.Records = nil
	if !found && len(out.Failures) == 0 {
		out.Completeness = model.NotCovered
		return
	}
	for _, d := range days {
		cov := model.Coverage{Market: out.Meta.Coverage.Market, Dates: &model.DateRange{Start: d, End: d}}
		rows := got[d]
		switch {
		case len(rows) == 0:
			fail(cov, model.ErrNotCovered, missing)
		case len(rows) > 1:
			fail(cov, model.ErrData, model.ErrVersionConflict)
		}
		out.Records = append(out.Records, rows...)
	}
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
}
