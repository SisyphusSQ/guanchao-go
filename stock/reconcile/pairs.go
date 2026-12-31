package reconcile

import (
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// DailyPairs 按日历对齐同一股票的两个原价结果，保留两侧均缺失的开市日。
// 同源复核不算独立性证明。输入按只读借用，不应在使用报告时改动。
func DailyPairs(q Request, left, right stock.DailyResult, terms Terms) (History, error) {
	if q.Validate() != nil || q.ID.Asset != model.AssetStock || q.ID.Market != model.MarketCN {
		return History{}, model.ErrInvalidRequest
	}
	ends := make(map[model.Date]time.Time)
	grouped, index := newReport(q, true, ends)
	if err := grouped.group(index, left, right); err != nil {
		return History{}, err
	}
	oneDay := func(d model.Date) stock.Window { return stock.Window{Dates: model.DateRange{Start: d, End: d}} }
	source := func(s Source, raw stock.DailyResult) HistorySource {
		r := HistorySource{Input: s.Meta, Output: s.Meta, From: stock.Day, Completeness: s.Completeness, Failures: s.Failures, Duplicates: s.Duplicates}
		for _, d := range raw.Gaps {
			r.Gaps = append(r.Gaps, stock.BarGap{Period: stock.Day, Window: oneDay(d), Reason: stock.ErrMissingDay})
		}
		for _, c := range raw.Conflicts {
			r.Conflicts = append(r.Conflicts, oneDay(c.Date))
		}
		return r
	}
	h := History{ID: q.ID, CalendarAsOf: q.AsOf, Period: stock.Day, Terms: terms, Left: source(grouped.Online, left), Right: source(grouped.File, right)}
	for _, d := range grouped.Days {
		pair := WindowPair{CalendarVersion: d.CalendarVersion, Window: oneDay(d.Date)}
		var l, r error
		pair.Left, l = dailySample(d.Online, h.Left.Input)
		pair.Right, r = dailySample(d.File, h.Right.Input)
		pair.Issue = errors.Join(d.CalendarError, l, r)
		if !d.Expected && pair.Issue == nil && (pair.Left != nil || pair.Right != nil) {
			pair.Issue = stock.ErrUnexpectedDay
		}
		if d.haltConflict() {
			pair.Issue = errors.Join(pair.Issue, calendar.ErrConflict)
		}
		if d.Expected {
			// 先保留按行选定的出处，再用同一版日历的实际末场判断取得时间。
			for _, v := range []*Sample{pair.Left, pair.Right} {
				if v != nil && !collected(v.Meta, d.Date, ends[d.Date]) {
					pair.Issue = errors.Join(pair.Issue, model.ErrTimeUncertain)
					break
				}
			}
		} else if pair.Issue == nil {
			continue
		}
		h.Pairs = append(h.Pairs, pair)
	}
	return h.finish(left.Result.Err(), right.Result.Err())
}

func dailySample(e Entry, input model.Provenance) (*Sample, error) {
	if len(e.Conflicts) > 0 {
		return nil, stock.ErrConflict
	}
	if len(e.Issues) > 0 || e.Affected {
		return nil, model.ErrNotCovered
	}
	if e.Record == nil {
		return nil, nil
	}
	for _, r := range e.Duplicates {
		if !reflect.DeepEqual(r.Value, e.Record.Value) {
			return nil, stock.ErrConflict
		}
	}
	if e.Record.Meta != nil {
		input = *e.Record.Meta
	}
	if input.Coverage.Dates == nil || !input.Coverage.Dates.Contains(e.Record.Value.Date) {
		return nil, model.ErrInvalidResult
	}
	return sample(e.Record.Value, input), nil
}

// BarPairs 比较两个 QueryBars 或 Aggregate 结果。按实际窗口而非原始日期标签对齐，
// 不在午休前后拼接窗口，不将未结束、截首尾或有缺口的窗口纳入完整比较。
func BarPairs(id model.InstrumentID, period stock.Period, left, right stock.BarResult, terms Terms) (History, error) {
	if id.Validate() != nil || id.Asset != model.AssetStock || id.Market != model.MarketCN {
		return History{}, model.ErrInvalidRequest
	}
	switch period {
	case stock.Minute1, stock.Minute5, stock.Minute15, stock.Minute30, stock.Minute60, stock.Week, stock.Month:
	default:
		return History{}, model.ErrInvalidRequest
	}
	h := History{ID: id, Period: period, Terms: terms}
	index := make(map[windowKey]int)
	if err := h.addBars(index, &h.Left, left, true); err != nil {
		return History{}, err
	}
	if err := h.addBars(index, &h.Right, right, false); err != nil {
		return History{}, err
	}
	slices.SortFunc(h.Pairs, func(a, b WindowPair) int { return keyFor(a.Window).compare(keyFor(b.Window)) })
	return h.finish(left.Result.Err(), right.Result.Err())
}
