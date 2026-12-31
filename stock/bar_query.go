package stock

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// QueryBars 从明确指定的原生周期读取全部页，按日历从早到晚返回。未注册时不会尝试合成。
func QueryBars(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q BarRequest) (BarResult, error) {
	return readBars(ctx, c, sel, q, q.Period)
}

// Aggregate 从指定的原生细周期查询后合成目标周期。Day 使用日线端点。
// 分钟合成分钟只接受更短且能整除目标的周期。周月只能由交易日或完整场次的分钟输入合成。
// 内置沪深北研究日线只提供日级历史快照，区间末日须早于 AsOf 的上海当地日。
func Aggregate(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q BarRequest, from Period) (BarResult, error) {
	fine, coarse := from.width(), q.Period.width()
	if q.Period.long() {
		if from != Day && fine == 0 {
			return BarResult{}, model.ErrUnsupported
		}
	} else if fine == 0 || coarse <= fine || coarse%fine != 0 {
		return BarResult{}, model.ErrUnsupported
	}
	return readBars(ctx, c, sel, q, from)
}

func inputBars(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q BarRequest, from Period) (model.Result[BarInput], error) {
	if from != Day {
		q.Period = from
		return guanchao.Query(ctx, c, BarEndpoint(), sel, q)
	}
	// 取全量原始页，细周期统一校验、归并，保留重复、冲突和每一条原始换算依据。
	daily, err := guanchao.Query(ctx, c, DailyEndpoint(), sel, DailyRequest{ID: q.ID, Dates: q.Dates})
	raw := model.Result[BarInput]{Meta: daily.Meta, Completeness: daily.Completeness, Failures: daily.Failures}
	for _, row := range daily.Records {
		v := BarInput{DailyInput: row.Value, Period: Day, Label: EndLabel}
		raw.Records = append(raw.Records, model.Record[BarInput]{Value: v, Meta: row.Meta})
	}
	return raw, err
}

type barStamp struct {
	date  model.Date
	at    time.Time
	label Label
}

type barReader struct {
	q      BarRequest
	out    BarResult
	rows   []model.Record[BarInput]
	index  map[barStamp][]int
	used   []bool
	failed map[model.Date]bool
}

func readBars(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q BarRequest, from Period) (BarResult, error) {
	if _, err := barScope(q); err != nil {
		return BarResult{}, model.NewError(model.ErrInvalidRequest, err)
	}
	if err := ctx.Err(); err != nil {
		return BarResult{}, err
	}
	dates, today, err := q.calendarRange()
	if err != nil {
		return BarResult{}, err
	}
	// DailyRequest 不带截止时刻。不能把事后取得的整根日线当成当时的盘中值，
	// 即使没有定稿标记而暂列 Provisional。自备的历史盘中快照仍依照各自场次处理。
	if from == Day {
		switch sel.Source {
		case builtin.MoneyTree, builtin.TickFlow, builtin.SH1:
			if q.Calendar.Info().Zone != "Asia/Shanghai" || q.AsOf.After(time.Now()) {
				return BarResult{}, model.ErrInvalidRequest
			}
			if q.Dates.End == today {
				return BarResult{}, model.NewError(model.ErrNotCovered, ErrBarBoundary)
			}
		}
	}
	raw, readErr := inputBars(ctx, c, sel, q, from)
	b := barReader{q: q, rows: raw.Records, index: make(map[barStamp][]int), used: make([]bool, len(raw.Records)), failed: make(map[model.Date]bool)}
	b.out.Input, b.out.From = raw.Meta, from
	result := &b.out.Result
	result.Meta, result.Completeness, result.Failures = raw.Meta, raw.Completeness, slices.Clone(raw.Failures)
	if from != q.Period && raw.Completeness != "" {
		result.Meta.Source = "stock.aggregate"
		result.Meta.Origin, result.Meta.Method, result.Meta.Precision = model.OriginDerived, model.MethodCompute, precision(q.Period)
		result.Meta.Collected = nil
		result.Meta.Delay = nil
	}
	if raw.Completeness != model.Complete && raw.Completeness != model.Partial {
		return b.out, readErr
	}
	if raw.Meta.Origin != model.OriginRaw || raw.Meta.Coverage.Dates == nil {
		return BarResult{}, model.NewError(model.ErrProtocol, model.ErrInvalidResult)
	}
	for _, f := range raw.Failures {
		if f.Instrument != nil && *f.Instrument != q.ID {
			return BarResult{}, model.ErrProtocol
		}
		b.mark(f.Coverage.Dates)
	}
	for i, row := range raw.Records {
		v := row.Value
		if err := ctx.Err(); err != nil {
			return BarResult{}, err
		}
		if v.ID != q.ID || v.Date.Validate() != nil || !q.Dates.Contains(v.Date) || v.Period != from ||
			(v.Label != StartLabel && v.Label != EndLabel) || (from.width() > 0) != (v.At != nil) || v.At != nil && v.At.String() == "" {
			b.invalid(i, "alignment", ErrBarAlignment)
			continue
		}
		m := raw.Meta
		if row.Meta != nil {
			m = *row.Meta
		}
		if m.Origin != model.OriginRaw || m.Coverage.Dates == nil || !m.Coverage.Dates.Contains(v.Date) {
			b.invalid(i, "provenance", model.ErrInvalidResult)
			continue
		}
		stamp := barStamp{date: v.Date, label: v.Label}
		if v.At != nil {
			stamp.at = v.At.Time().UTC()
		}
		b.index[stamp] = append(b.index[stamp], i)
	}
	if err := b.walk(ctx, dates, today); err != nil {
		return BarResult{}, err
	}
	for i, used := range b.used {
		if !used {
			b.invalid(i, "alignment", ErrBarAlignment)
		}
	}
	for i := range result.Records {
		bar := &result.Records[i].Value
		if b.affected(bar.Window.Dates) {
			bar.Incomplete = true
			bar.Status = Provisional
		}
	}
	if len(result.Failures) > 0 {
		result.Completeness = model.Partial
		if len(result.Records) == 0 && raw.Completeness == model.Complete {
			result.Completeness = model.Failed
		}
	}
	return b.out, errors.Join(readErr, result.Err())
}

func (b *barReader) mark(dates *model.DateRange) {
	if dates == nil {
		dates = &b.q.Dates
	}
	for d := dates.Start; ; {
		b.failed[d] = true
		if d == dates.End {
			break
		}
		d, _ = d.AddDays(1)
	}
}

func (b *barReader) affected(dates model.DateRange) bool {
	if len(b.failed) == 0 {
		return false
	}
	for date := dates.Start; ; {
		if b.failed[date] {
			return true
		}
		if date == dates.End {
			return false
		}
		date, _ = date.AddDays(1)
	}
}

func (b *barReader) fail(dates model.DateRange, field string, kind model.ErrorKind, err error) {
	b.out.Result.Failures = append(b.out.Result.Failures, model.Failure{
		Instrument: &b.q.ID, Object: field, Coverage: model.Coverage{Market: b.q.ID.Market, Dates: &dates}, Err: model.NewError(kind, err),
	})
}

func (b *barReader) invalid(i int, field string, cause error) {
	b.used[i] = true
	v := b.rows[i].Value
	dates := b.q.Dates
	if v.Date.Validate() == nil && dates.Contains(v.Date) {
		dates = model.DateRange{Start: v.Date, End: v.Date}
	}
	b.mark(&dates)
	b.fail(dates, field, model.ErrData, &BarError{Date: v.Date, At: copyOf(v.At), Field: field, cause: cause})
}

func (b *barReader) gap(p Period, w Window, reason error) {
	field, kind := "bar_gap", model.ErrData
	var cause *BarError
	switch {
	case errors.Is(reason, ErrBarGap):
		kind = model.ErrNotCovered
	case errors.Is(reason, ErrBarBoundary):
		field, kind = "boundary", model.ErrNotCovered
	case errors.Is(reason, ErrBarConflict):
		field = "conflict"
	case errors.Is(reason, ErrBarTerms):
		field = "terms"
	case errors.As(reason, &cause):
		field = cause.Field
	}
	b.out.Gaps = append(b.out.Gaps, BarGap{Period: p, Window: w, Field: field, Reason: reason})
	dates := w.Dates
	dates.Start = max(b.q.Dates.Start, dates.Start)
	dates.End = min(b.q.Dates.End, dates.End)
	b.fail(dates, field, kind, reason)
}

// 一个实际区间最多选一个输入。相邻区间共用时间端点时，起止方向负责消歧。
func (b *barReader) take(s slot) (model.Record[BarInput], DailyBar, bool) {
	var unique []model.Record[BarInput]
	for _, label := range []Label{StartLabel, EndLabel} {
		key := s.stamp(label)
		for _, i := range b.index[key] {
			b.used[i] = true
			r := b.rows[i]
			if slices.ContainsFunc(unique, func(other model.Record[BarInput]) bool { return reflect.DeepEqual(r.Value, other.Value) }) {
				b.out.Duplicates = append(b.out.Duplicates, r)
			} else {
				unique = append(unique, r)
			}
		}
	}
	var zero model.Record[BarInput]
	if len(unique) == 0 {
		if s.closed {
			b.gap(b.out.From, s.Window, ErrBarGap)
		} else {
			b.out.Pending = append(b.out.Pending, s.Window)
		}
		return zero, DailyBar{}, false
	}
	if len(unique) > 1 {
		b.out.Conflicts = append(b.out.Conflicts, BarConflict{Window: s.Window, Records: unique})
		b.gap(b.out.From, s.Window, ErrBarConflict)
		return zero, DailyBar{}, false
	}
	r := unique[0]
	bar, err := NormalizeDaily(r.Value.DailyInput)
	if err != nil {
		var field *FieldError
		name := "record"
		if errors.As(err, &field) {
			name = field.Field
		}
		b.gap(b.out.From, s.Window, &BarError{Date: r.Value.Date, At: r.Value.At, Field: name, cause: err})
		return zero, DailyBar{}, false
	}
	if !s.closed && bar.Status == Final {
		b.gap(b.out.From, s.Window, &BarError{Date: bar.Date, At: r.Value.At, Field: "status", cause: ErrBarAlignment})
		return zero, DailyBar{}, false
	}
	if s.closed && (b.out.From.long() || b.out.From == Day) {
		// 周月用末个应报日，合成用各输入日。场次未知时只核日期，不猜收盘。
		collected := b.out.Input.Collected
		if r.Meta != nil {
			collected = r.Meta.Collected
		}
		if collected != nil {
			day, err := model.DateAt(collected.Time(), b.q.Calendar.Info().Zone)
			if err != nil || day < s.last || collected.Time().Before(s.sessionEnd) {
				// 保留来源输入及其状态，emit 将有缺口的成品标为未定稿。
				b.gap(b.out.From, s.Window, &BarError{Date: bar.Date, Field: "collected", cause: model.ErrTimeUncertain})
			}
		}
	}
	return r, bar, true
}
