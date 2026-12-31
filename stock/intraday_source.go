package stock

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// EventSeries 声明调用方有权处理的单版数据。Window 限定可查询范围，Gaps 记录已知缺口，
// 不能从首末行和相邻记录的时间差推断。严格查询须另行核实覆盖边界。
type EventSeries struct {
	Window    EventWindow
	Gaps      []model.TimeRange
	Precision model.TimePrecision
	Delay     *time.Duration
	Collected *model.Instant
	PageSize  int
}

// EventSource 按来源原顺序只读翻页。每个实例绑定一个标的、范围及粒度。
type EventSource[Q, I any] struct {
	meta     model.Provenance
	scope    guanchao.Scope
	series   EventSeries
	rows     []I
	endpoint *guanchao.Endpoint[Q, I]
	request  func(Q) (EventWindow, error)
	stamp    func(I) Event
	clone    func(I) I
	interval time.Duration
}

// NewBookSource 复制自有盘口序列，注册时仅声明盘口快照能力。
func NewBookSource(name string, series EventSeries, rows []BookInput) (*EventSource[BookRequest, BookInput], error) {
	s := &EventSource[BookRequest, BookInput]{
		endpoint: BookEndpoint(), stamp: func(v BookInput) Event { return v.Event }, clone: cloneBook,
		request: func(q BookRequest) (EventWindow, error) { _, err := q.scope(); return q.EventWindow, err },
	}
	return s.init(name, series, rows, "snapshot")
}

// NewTradeSource 只接受一种真实粒度。只有 Tick 声明才注册逐笔端点。
// 调用方须另行确认实际序号、授权、成交口径和覆盖事实。
func NewTradeSource(name string, series EventSeries, grain TradeGrain, rows []TradeInput) (*EventSource[TradeRequest, TradeInput], error) {
	if !grain.valid() {
		return nil, model.ErrInvalidRequest
	}
	for _, v := range rows {
		if v.Grain != grain {
			return nil, model.NewError(model.ErrData, ErrTradeGrain)
		}
	}
	s := &EventSource[TradeRequest, TradeInput]{
		endpoint: tradeRoute(grain), stamp: func(v TradeInput) Event { return v.Event }, clone: cloneTrade, interval: grain.Interval,
		request: func(q TradeRequest) (EventWindow, error) {
			if q.Grain != grain {
				return EventWindow{}, model.ErrUnsupported
			}
			_, err := q.scope()
			return q.EventWindow, err
		},
	}
	label := "trade"
	if grain.Kind == Tick {
		label = "tick"
	}
	return s.init(name, series, rows, label)
}

func (s *EventSource[Q, I]) init(name string, info EventSeries, rows []I, grain string) (*EventSource[Q, I], error) {
	return s.load(name, info, rows, grain, func(e Event) error {
		if e.Sequence == 0 && (grain != "snapshot" || len(rows) != 1) {
			return &EventError{Field: "sequence", cause: model.ErrInvalidValue}
		}
		return info.Window.identity(e)
	})
}

func (s *EventSource[Q, I]) load(name string, info EventSeries, rows []I, grain string, check func(Event) error) (*EventSource[Q, I], error) {
	scope, err := info.Window.scope(grain)
	if err != nil || info.PageSize < 1 || info.Precision == model.PrecisionDate {
		return nil, model.ErrInvalidRequest
	}
	info.Gaps = slices.Clone(info.Gaps)
	for _, gap := range info.Gaps {
		if gap.Validate() != nil || !gap.Start.Before(gap.End) || gap.Start.Before(scope.Times.Start) || gap.End.After(scope.Times.End) {
			return nil, model.ErrInvalidRequest
		}
	}
	s.series, s.scope = info, scope
	s.meta = model.Provenance{Source: name, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: info.Precision,
		Delay: copyOf(info.Delay), Collected: copyOf(info.Collected), Coverage: model.Coverage{Market: scope.Market, Times: scope.Times}}
	if err := s.meta.Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	s.rows = make([]I, len(rows))
	for i, v := range rows {
		e := s.stamp(v)
		if err := check(e); err != nil {
			return nil, eventFailure(info.Window, e.Sequence, "identity", err).Err
		}
		if e.At.Time().Add(s.interval).After(scope.Times.End) {
			return nil, model.NewError(model.ErrData, ErrSliceBoundary)
		}
		s.rows[i] = s.clone(v)
	}
	return s, nil
}

// Register 声明该来源的精确路径，方式固定为 MethodCustom。
func (s *EventSource[Q, I]) Register(c *guanchao.Client) error {
	return s.RegisterFor(c, guanchao.Local)
}

// RegisterFor 指定这一个盘口、成交或分笔来源可用的环境，不连带注册其他粒度。
func (s *EventSource[Q, I]) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if s == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, s.endpoint, s.meta.Source, s.meta.Method, []guanchao.Scope{s.scope}, s, env)
}

// FetchPage 按源记录位置续取。已知时间缺口在末页与可读行同时交付。
func (s *EventSource[Q, I]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[I], error) {
	var page guanchao.Page[I]
	if s == nil || s.request == nil {
		return page, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return page, err
	}
	w, err := s.request(q)
	if err != nil {
		return page, err
	}
	start := 0
	if cursor != "" {
		start, err = strconv.Atoi(cursor)
		if err != nil || start <= 0 || start >= len(s.rows) || strconv.Itoa(start) != cursor {
			return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
		}
	}
	r := &page.Result
	r.Meta = s.meta
	r.Meta.Collected, r.Meta.Delay = copyOf(s.meta.Collected), copyOf(s.meta.Delay)
	r.Meta.Coverage.Times = copyOf(&w.Times)
	span := s.series.Window
	if w.ID != span.ID || w.Day != span.Day || w.Version != span.Version || w.Times.Start.Before(span.Times.Start) || w.Times.End.After(span.Times.End) {
		r.Completeness = model.NotCovered
		return page, nil
	}
	r.Completeness = model.Complete
	page.Info.Snapshot = w.Version
	for i := start; i < len(s.rows); i++ {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[I]{}, err
		}
		v := s.rows[i]
		if !w.Times.Contains(s.stamp(v).At.Time()) {
			continue
		}
		if len(r.Records) == s.series.PageSize {
			page.Next = strconv.Itoa(i)
			return page, nil
		}
		r.Records = append(r.Records, model.Record[I]{Value: s.clone(v)})
	}
	for _, gap := range s.series.Gaps {
		if !gap.Start.Before(w.Times.End) || !gap.End.After(w.Times.Start) {
			continue
		}
		clipped := w
		if gap.Start.After(clipped.Times.Start) {
			clipped.Times.Start = gap.Start
		}
		if gap.End.Before(clipped.Times.End) {
			clipped.Times.End = gap.End
		}
		r.Failures = append(r.Failures, model.Failure{Instrument: &w.ID, Object: "time_gap",
			Coverage: model.Coverage{Market: w.ID.Market, Times: &clipped.Times}, Err: model.NewError(model.ErrNotCovered, ErrEventGap)})
	}
	if s.interval > 0 && w.Times.Start.After(span.Times.Start) {
		for _, v := range s.rows {
			if err := ctx.Err(); err != nil {
				return guanchao.Page[I]{}, err
			}
			e := s.stamp(v)
			if e.At.Time().Before(w.Times.Start) && e.At.Time().Add(s.interval).After(w.Times.Start) {
				r.Failures = append(r.Failures, eventFailure(w, e.Sequence, "interval", ErrSliceBoundary))
				break
			}
		}
	}
	if len(r.Failures) > 0 {
		r.Completeness = model.Partial
	}
	return page, nil
}

func cloneAmount(v *model.Value) *model.Value {
	if v == nil {
		return nil
	}
	c := *v
	c.Number = copyOf(v.Number)
	return &c
}

func cloneBook(v BookInput) BookInput {
	v.Lot = copyOf(v.Lot)
	levels := func(src []LevelInput) []LevelInput {
		dst := slices.Clone(src)
		for i, l := range dst {
			dst[i].Price, dst[i].Quantity = cloneAmount(l.Price), cloneAmount(l.Quantity)
		}
		return dst
	}
	v.Bids, v.Asks = levels(v.Bids), levels(v.Asks)
	return v
}

func cloneTrade(v TradeInput) TradeInput {
	v.Price.Number, v.Volume.Number = copyOf(v.Price.Number), copyOf(v.Volume.Number)
	v.Lot, v.Amount = copyOf(v.Lot), cloneAmount(v.Amount)
	return v
}
