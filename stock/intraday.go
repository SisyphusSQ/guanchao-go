package stock

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// EventWindow 是沪深北单只股票、同一交易日内左闭右开的时间范围。
// Version 标识同一版、同一序号空间的来源数据，只使用公开标签。
type EventWindow struct {
	ID      model.InstrumentID
	Day     model.Date
	Version string
	Times   model.TimeRange
}

func (w EventWindow) scope(grain string) (guanchao.Scope, error) {
	if w.ID.Validate() != nil || w.ID.Asset != model.AssetStock || !cnVenue(w.ID.Venue) ||
		!versionName.MatchString(w.Version) || w.Times.Validate() != nil || !w.Times.Start.Before(w.Times.End) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for _, at := range []time.Time{w.Times.Start, w.Times.End.Add(-time.Nanosecond)} {
		if d, err := model.DateAt(at, "Asia/Shanghai"); err != nil || d != w.Day {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	return guanchao.Scope{Market: w.ID.Market, Venue: w.ID.Venue, Asset: w.ID.Asset, Granularity: grain, Times: &w.Times}, nil
}

// SequenceRange 仅用于来源保证在所选范围内连续编号的序列，首尾均包含。
type SequenceRange struct{ First, Last uint64 }

// Event 是来源报告的盘中记录身份。Sequence 是同一序列内的唯一正整数，
// 不得由行号、时刻或排序名次代填。单帧盘口没有序号时可留零。At 是业务时刻。
type Event struct {
	ID       model.InstrumentID
	Day      model.Date
	Version  string
	At       model.Instant
	Sequence uint64
	Basis    PriceBasis
}

func (w EventWindow) identity(e Event) error {
	switch {
	case e.ID != w.ID:
		return model.ErrInvalidInstrumentID
	case e.Day != w.Day || !w.Times.Contains(e.At.Time()):
		return model.ErrInvalidTime
	case e.Version != w.Version:
		return guanchao.ErrSnapshotChanged
	case e.Basis != Unadjusted:
		return ErrPriceBasis
	}
	return nil
}

// EventResult 保留全部可读记录和独立证据。SequenceGaps 仅在提供连续序号
// 范围时计算。乱序指接收顺序，结果总按源序号升序。
type EventResult[T any] struct {
	Window       EventWindow
	Result       model.Result[T]
	Expected     *SequenceRange
	SequenceGaps []SequenceRange
	OutOfOrder   bool
	Duplicates   []model.Record[T]
	Conflicts    [][]model.Record[T]
}

var (
	// ErrSequenceGap 表示已确认的连续序列缺号。
	ErrSequenceGap = errors.New("missing source sequence")
	// ErrEventOrder 表示按源端序号排列后业务时间仍倒退。
	ErrEventOrder = errors.New("inconsistent event time order")
	// ErrEventGap 表示来源明确缺少一段时间的覆盖。
	ErrEventGap = errors.New("uncovered intraday interval")
)

// EventError 标明出错的源序号和字段，盘口错误另有买卖侧和档号。
type EventError struct {
	Sequence uint64
	Field    string
	Side     string
	Rank     int
	cause    error
}

func (e *EventError) Error() string { return "stock.intraday: " + e.Field }
func (e *EventError) Unwrap() error { return e.cause }

func eventFailure(w EventWindow, seq uint64, name string, cause error) model.Failure {
	kind := model.ErrData
	if errors.Is(cause, model.ErrNotCovered) || errors.Is(cause, ErrSequenceGap) || errors.Is(cause, guanchao.ErrTruncated) {
		kind = model.ErrNotCovered
	}
	if errors.Is(cause, guanchao.ErrSnapshotChanged) || errors.Is(cause, model.ErrProtocol) {
		kind = model.ErrProtocol
	}
	var issue *EventError
	if !errors.As(cause, &issue) {
		issue = &EventError{Sequence: seq, Field: name, cause: cause}
	}
	return model.Failure{Instrument: &w.ID, Object: issue.Field, Coverage: model.Coverage{Market: w.ID.Market, Times: &w.Times},
		Err: model.NewError(kind, issue)}
}

func validExpected(expected *SequenceRange) bool {
	return expected == nil || expected.First > 0 && expected.First <= expected.Last
}

func checkEvents[I, T any](w EventWindow, expected *SequenceRange, raw model.Result[I], total *int, readErr error,
	event func(I) Event, convert func(I) (T, []model.Failure, error)) (EventResult[T], error) {
	out := EventResult[T]{Window: w, Expected: copyOf(expected)}
	r := &out.Result
	r.Meta, r.Completeness, r.Failures = raw.Meta, raw.Completeness, slices.Clone(raw.Failures)
	for _, f := range r.Failures {
		if f.Instrument != nil && *f.Instrument != w.ID {
			return EventResult[T]{}, model.ErrProtocol
		}
	}
	if raw.Completeness != model.Complete && raw.Completeness != model.Partial {
		return out, readErr
	}
	if len(raw.Records) == 0 && raw.Meta.Origin != model.OriginRaw {
		return EventResult[T]{}, model.ErrProtocol
	}
	var prev uint64
	groups := make(map[uint64][]model.Record[T])
	stamps := make(map[uint64]time.Time)
	for _, row := range raw.Records {
		e := event(row.Value)
		n := e.Sequence
		if err := w.identity(e); err != nil {
			r.Failures = append(r.Failures, eventFailure(w, n, "identity", err))
			continue
		}
		if n == 0 && len(raw.Records) != 1 || expected != nil && (n < expected.First || n > expected.Last) {
			r.Failures = append(r.Failures, eventFailure(w, n, "sequence", model.ErrProtocol))
			continue
		}
		meta := raw.Meta
		if row.Meta != nil {
			meta = *row.Meta
		}
		if meta.Origin != model.OriginRaw || meta.Coverage.Times == nil || !meta.Coverage.Times.Contains(e.At.Time()) ||
			meta.Precision == model.PrecisionDate || meta.Collected != nil && meta.Collected.Time().Before(e.At.Time()) {
			r.Failures = append(r.Failures, eventFailure(w, n, "provenance", model.ErrProtocol))
			continue
		}
		v, issues, err := convert(row.Value)
		r.Failures = append(r.Failures, issues...)
		if err != nil {
			r.Failures = append(r.Failures, eventFailure(w, n, "event", err))
			continue
		}
		if n < prev {
			out.OutOfOrder = true
		}
		prev = n
		record := model.Record[T]{Value: v, Meta: &meta}
		if slices.ContainsFunc(groups[n], func(other model.Record[T]) bool {
			return reflect.DeepEqual(other.Value, v) && other.Meta.Precision == meta.Precision && reflect.DeepEqual(other.Meta.Delay, meta.Delay)
		}) {
			out.Duplicates = append(out.Duplicates, record)
			continue
		}
		groups[n] = append(groups[n], record)
		stamps[n] = e.At.Time()
	}
	// 同序号的重放或冲突只占一个业务键。无效行已另报，不用剔除后的数量推断来源截断。
	if total != nil && len(r.Failures) == 0 && len(groups) != *total {
		var cause error = model.ErrProtocol
		if len(groups) < *total {
			cause = guanchao.ErrTruncated
		}
		r.Failures = append(r.Failures, eventFailure(w, 0, "total", cause))
	}
	var lastTime time.Time
	var lastSeq uint64
	if expected != nil {
		lastSeq = expected.First - 1
	}
	for _, n := range slices.Sorted(maps.Keys(groups)) {
		list := groups[n]
		if len(list) > 1 {
			out.Conflicts = append(out.Conflicts, list)
			r.Failures = append(r.Failures, eventFailure(w, n, "conflict", guanchao.ErrKeyConflict))
			continue
		}
		if stamps[n].Before(lastTime) {
			r.Failures = append(r.Failures, eventFailure(w, n, "order", ErrEventOrder))
		}
		if expected != nil && n-lastSeq > 1 {
			out.SequenceGaps = append(out.SequenceGaps, SequenceRange{First: lastSeq + 1, Last: n - 1})
		}
		r.Records = append(r.Records, list[0])
		lastSeq, lastTime = n, stamps[n]
	}
	if expected != nil && lastSeq < expected.Last {
		out.SequenceGaps = append(out.SequenceGaps, SequenceRange{First: lastSeq + 1, Last: expected.Last})
	}
	for _, gap := range out.SequenceGaps {
		r.Failures = append(r.Failures, eventFailure(w, gap.First, "gap", ErrSequenceGap))
	}
	if len(r.Failures) == len(raw.Failures) {
		return out, readErr
	}
	r.Completeness = model.Partial
	if len(r.Records) == 0 && raw.Completeness == model.Complete {
		r.Completeness = model.Failed
	}
	return out, errors.Join(readErr, r.Err())
}

func priceAndShares(price, quantity model.Value, lot *model.QuantitySpec) (model.Conversion, model.Conversion, error) {
	var none model.Conversion
	p, err := price.Convert(model.UnitCurrency, nil)
	if err != nil {
		return none, none, err
	}
	if quantity.Unit != model.UnitShare && quantity.Unit != model.UnitTenThousandShares && quantity.Unit != model.UnitLot {
		return none, none, model.ErrUnitMismatch
	}
	q, err := quantity.Convert(model.UnitShare, lot)
	if err != nil {
		return none, none, err
	}
	if p.Normalized.Number == nil || p.Normalized.Number.Sign() <= 0 || q.Normalized.Number == nil || q.Normalized.Number.Sign() <= 0 {
		return none, none, model.ErrInvalidValue
	}
	return p, q, nil
}
