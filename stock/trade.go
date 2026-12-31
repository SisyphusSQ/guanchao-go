package stock

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// TradeKind 标记来源实际提供的粒度。
type TradeKind string

const (
	// Tick 是来源确认的单笔成交。
	Tick TradeKind = "tick"
	// TimeSlice 是按固定时长汇总的分笔。
	TimeSlice TradeKind = "slice"
	// Grouped 是有实际合并笔数的非定时聚合。
	Grouped TradeKind = "grouped"
)

// TradeGrain 在严格查询时由请求和来源明确给出。TradeDetail 允许零值表示未知。
// Interval 仅用于时间片，左端点为 At。
type TradeGrain struct {
	Kind     TradeKind
	Interval time.Duration
}

func (g TradeGrain) valid() bool {
	switch g.Kind {
	case Tick, Grouped:
		return g.Interval == 0
	case TimeSlice:
		return g.Interval > 0
	}
	return false
}

// Direction 保留来源明确的成交方向。上涨、下跌和中性不代表主动买入或卖出。
type Direction string

const (
	DirectionUnknown Direction = "unknown"
	BuyerInitiated   Direction = "buyer_initiated"
	SellerInitiated  Direction = "seller_initiated"
	Uptick           Direction = "up"
	Downtick         Direction = "down"
	Neutral          Direction = "neutral"
)

func (d Direction) valid() bool {
	switch d {
	case "", DirectionUnknown, BuyerInitiated, SellerInitiated, Uptick, Downtick, Neutral:
		return true
	}
	return false
}

// TradeRequest 只读取明确的来源粒度，不自动降级。Expected 为可选的连续序号依据。
type TradeRequest struct {
	EventWindow
	Grain    TradeGrain
	Expected *SequenceRange
}

func (q TradeRequest) scope() (guanchao.Scope, error) {
	if !q.Grain.valid() || !validExpected(q.Expected) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if q.Grain.Kind == Tick {
		return q.EventWindow.scope("tick")
	}
	return q.EventWindow.scope("trade")
}

// TradeInput 的 Price 是来源报告价格，Volume 和 Amount 只对应本记录。
// Count 为实报合并笔数，0 表示未提供。缺少成交额不能用价格乘股数补造。
type TradeInput struct {
	Event
	Grain         TradeGrain
	Direction     Direction
	Count         uint64
	Price, Volume model.Value
	Amount        *model.Value
	Lot           *model.QuantitySpec
}

// Trade 量额均保留原始口径和归一值。分笔或聚合的价格不代表其中每笔成交。
type Trade struct {
	Event
	Grain         TradeGrain
	Direction     Direction
	Count         uint64
	Price, Volume model.Conversion
	Amount        *model.Conversion
}

// TradeResult 的粒度在空结果中也可检查。
type TradeResult struct {
	EventResult[Trade]
	Grain TradeGrain
}

var (
	// ErrTradeGrain 表示来源与请求的合并方式、时间片或笔数不符。
	ErrTradeGrain = errors.New("inconsistent trade grain")
	// ErrSliceBoundary 表示时间片被截断、尚未结束或相邻时间片发生重叠。
	ErrSliceBoundary = errors.New("partial or overlapping trade slice")
	tickEndpoint     = guanchao.NewEndpoint[TradeRequest, TradeInput]("stock.ticks", func(q TradeRequest) (guanchao.Scope, error) {
		if q.Grain.Kind != Tick {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return q.scope()
	})
	tradeEndpoint = guanchao.NewEndpoint[TradeRequest, TradeInput]("stock.trades", func(q TradeRequest) (guanchao.Scope, error) {
		if q.Grain.Kind == Tick {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return q.scope()
	})
)

// TickEndpoint 返回真实逐笔专用端点。
func TickEndpoint() *guanchao.Endpoint[TradeRequest, TradeInput] {
	ep := *tickEndpoint
	return &ep
}

// TradeEndpoint 返回时间片分笔及其他聚合成交端点。
func TradeEndpoint() *guanchao.Endpoint[TradeRequest, TradeInput] {
	ep := *tradeEndpoint
	return &ep
}

func tradeRoute(g TradeGrain) *guanchao.Endpoint[TradeRequest, TradeInput] {
	if g.Kind == Tick {
		return TickEndpoint()
	}
	return TradeEndpoint()
}

// QueryTrades 按所请求粒度分派，拒绝混入其他粒度的行，并检查按序排列后时间片是否重叠。
func QueryTrades(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q TradeRequest) (TradeResult, error) {
	raw, total, err := guanchao.QueryWithTotal(ctx, c, tradeRoute(q.Grain), sel, q)
	out, err := checkEvents(q.EventWindow, q.Expected, raw, total, err, func(v TradeInput) Event { return v.Event }, q.normalize)
	r := &out.Result
	if q.Grain.Kind == TimeSlice {
		for i, row := range r.Records {
			v := row.Value
			end := v.At.Time().Add(q.Grain.Interval)
			if end.After(row.Meta.Coverage.Times.End) || row.Meta.Collected != nil && end.After(row.Meta.Collected.Time()) ||
				i > 0 && v.At.Time().Before(r.Records[i-1].Value.At.Time().Add(q.Grain.Interval)) {
				f := eventFailure(q.EventWindow, v.Sequence, "interval", ErrSliceBoundary)
				r.Completeness = model.Partial
				r.Failures = append(r.Failures, f)
				err = errors.Join(err, model.ErrPartial, f.Err)
				break
			}
		}
	}
	return TradeResult{EventResult: out, Grain: q.Grain}, err
}

func (q TradeRequest) normalize(in TradeInput) (Trade, []model.Failure, error) {
	if in.Sequence == 0 {
		return Trade{}, nil, &EventError{Field: "sequence", cause: model.ErrInvalidValue}
	}
	if in.Grain != q.Grain || in.Grain.Kind == Tick && in.Count > 1 || in.Grain.Kind == Grouped && in.Count < 2 {
		return Trade{}, nil, ErrTradeGrain
	}
	if in.Grain.Kind == TimeSlice && in.At.Time().Add(in.Grain.Interval).After(q.Times.End) {
		return Trade{}, nil, ErrSliceBoundary
	}
	if !in.Direction.valid() {
		return Trade{}, nil, model.ErrInvalidValue
	}
	if in.Direction == "" {
		in.Direction = DirectionUnknown
	}
	p, v, err := priceAndShares(in.Price, in.Volume, in.Lot)
	if err != nil {
		return Trade{}, nil, err
	}
	row := Trade{Event: in.Event, Grain: in.Grain, Direction: in.Direction, Count: in.Count, Price: p, Volume: v}
	if in.Amount != nil {
		c, err := in.Amount.Convert(model.UnitCurrency, nil)
		if err != nil {
			return Trade{}, nil, err
		}
		if c.Normalized.Currency != p.Normalized.Currency {
			return Trade{}, nil, model.ErrInvalidCurrency
		}
		if n := c.Normalized.Number; n != nil && n.Sign() < 0 {
			return Trade{}, nil, model.ErrInvalidValue
		}
		row.Amount = &c
	}
	return row, nil, nil
}
