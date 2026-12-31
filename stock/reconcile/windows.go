package reconcile

import (
	"cmp"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 日期范围、真实起止时刻共同标识窗口。统一偏移后，左右标签不同仍可对齐相同区间。
type windowKey struct {
	dates       model.DateRange
	open, close time.Time
}

func keyFor(w stock.Window) windowKey {
	key := windowKey{dates: w.Dates}
	if w.Times != nil {
		key.open, key.close = w.Times.Start.UTC(), w.Times.End.UTC()
	}
	return key
}
func (k windowKey) compare(other windowKey) int {
	return cmp.Or(cmp.Compare(k.dates.Start, other.dates.Start), cmp.Compare(k.dates.End, other.dates.End), k.open.Compare(other.open), k.close.Compare(other.close))
}

func (h *History) addBars(index map[windowKey]int, source *HistorySource, b stock.BarResult, left bool) error {
	if err := b.Result.Validate(); err != nil {
		return err
	}
	src, m := b.Input, b.Result.Meta
	if src.Validate() != nil || src.Origin != model.OriginRaw || src.Coverage.Market != h.ID.Market || src.Coverage.Dates == nil ||
		m.Coverage.Market != h.ID.Market || m.Coverage.Dates == nil || *src.Coverage.Dates != *m.Coverage.Dates {
		return model.ErrInvalidResult
	}
	native := b.From == h.Period
	if native {
		if m.Origin != model.OriginRaw || m.Source != src.Source || m.Method != src.Method {
			return model.ErrInvalidResult
		}
	} else if m.Origin != model.OriginDerived || m.Method != model.MethodCompute {
		return model.ErrInvalidResult
	}
	*source = HistorySource{Input: src, Output: m, From: b.From, Completeness: b.Result.Completeness, Failures: b.Result.Failures, Duplicates: len(b.Duplicates), Gaps: b.Gaps, Pending: b.Pending}
	for _, c := range b.Conflicts {
		source.Conflicts = append(source.Conflicts, c.Window)
	}
	for _, row := range b.Result.Records {
		v := row.Value
		if v.ID != h.ID || v.Period != h.Period || !src.Coverage.Dates.Contains(v.Date) || v.Window.Dates.Validate() != nil || !v.Window.Dates.Contains(v.Date) {
			return model.ErrInvalidResult
		}
		if (v.Window.Times == nil) != (h.Period == stock.Month || h.Period == stock.Week) || v.Window.Times != nil && v.Window.Times.Validate() != nil {
			return stock.ErrBarAlignment
		}
		if w := v.Window.Times; w != nil {
			if v.At == nil || v.Label != stock.StartLabel && v.Label != stock.EndLabel || !w.Start.Before(w.End) {
				return stock.ErrBarAlignment
			}
			at := w.Start
			if v.Label == stock.EndLabel {
				at = w.End
			}
			if !v.At.Time().Equal(at) {
				return stock.ErrBarAlignment
			}
		} else if v.At != nil {
			return stock.ErrBarAlignment
		}
		key := keyFor(v.Window)
		i, ok := index[key]
		if !ok {
			i = len(h.Pairs)
			index[key] = i
			h.Pairs = append(h.Pairs, WindowPair{Window: v.Window})
		}
		pair := &h.Pairs[i]
		slot := &pair.Right
		if left {
			slot = &pair.Left
		}
		if *slot != nil {
			return stock.ErrBarConflict
		}
		meta := src
		if row.Meta != nil {
			if !belongsTo(row.Meta, src, v.Date) {
				return model.ErrInvalidResult
			}
			meta = *row.Meta
		}
		s := sample(v.DailyBar, meta)
		s.Inputs = v.Inputs
		*slot = s
		if v.Incomplete || v.InProgress || pair.Window.Short != v.Window.Short {
			pair.Issue = errors.Join(pair.Issue, stock.ErrBarBoundary)
		}
		if v.Count <= 0 || v.Count != len(v.Inputs) || native && v.Count != 1 {
			return model.ErrInvalidResult
		}
		for _, r := range v.Inputs {
			in := r.Value
			if in.ID != h.ID || in.Period != b.From || !v.Window.Dates.Contains(in.Date) || in.Basis != stock.Unadjusted ||
				in.Version != v.Version || !belongsTo(r.Meta, src, in.Date) {
				return model.ErrInvalidResult
			}
		}
	}
	return nil
}
