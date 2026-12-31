package signal

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// LimitTransition 按成交价是否位于同一侧限价记录状态变化，不声明未成交委托的状态。
type LimitTransition string

const (
	LimitFirstHit LimitTransition = "first_hit"
	LimitOpened   LimitTransition = "opened"
	LimitResealed LimitTransition = "resealed"
)

// LimitEvent 以来源序号定位成交，时间精度未知时不提供时刻。
type LimitEvent struct {
	Kind      LimitTransition
	Sequence  uint64
	Price     model.Decimal
	At        *model.Instant
	Precision model.TimePrecision
}

// LimitPath 只在全天独立逐笔与定稿日线均核对成功后提供。
// First、Last 对应首次触及和最后一次进入限价的成交，不是最后一笔同价成交。
type LimitPath struct {
	First, Last       *LimitEvent
	Openings, Reseals int
	Events            []LimitEvent
}

func (p *LimitPath) observe(seq uint64, at model.Instant, precision model.TimePrecision, price, limit model.Decimal) {
	active := p.Last != nil && p.Events[len(p.Events)-1].Kind != LimitOpened
	hit := price.Cmp(limit) == 0
	if active == hit {
		return
	}
	e := LimitEvent{Sequence: seq, Price: price, Precision: precision}
	if precision != model.PrecisionUnknown && precision != model.PrecisionDate {
		e.At = &at
	}
	switch {
	case !hit:
		e.Kind = LimitOpened
		p.Openings++
	case p.First == nil:
		e.Kind = LimitFirstHit
		p.First, p.Last = &e, &e
	default:
		e.Kind = LimitResealed
		p.Last = &e
		p.Reseals++
	}
	p.Events = append(p.Events, e)
}

func (d *LimitDay) path(ctx context.Context, in LimitInput, asOf time.Time) error {
	t := in.Trades
	if t == nil || in.Terms == nil || in.Daily == nil || t.Window.Times.End.After(asOf) {
		return model.ErrNotCovered
	}
	if t.Grain.Kind != stock.Tick {
		return stock.ErrTradeGrain
	}
	comparison, err := stock.CompareTradeDay(*t, *in.Daily, *in.Terms)
	if comparison.Window.Day != "" {
		d.Comparison = &comparison
	}
	if err != nil {
		return err
	}
	if comparison.Volume.Difference.Sign() != 0 || comparison.Amount.Difference.Sign() != 0 {
		return model.ErrData
	}

	// 先在局部变量中复原。即便只缺末笔，也不能把不完整路径作为全天结果发布。
	var upper, lower LimitPath
	var low, high, last model.Decimal
	var previous time.Time
	for i, row := range t.Result.Records {
		if err := ctx.Err(); err != nil {
			return err
		}
		v := row.Value
		x := v.Price.Normalized
		if x.Number == nil || x.Unit != model.UnitCurrency || !d.Rule.onGrid(x.Number) ||
			v.Count > 1 || v.Volume.Normalized.Number.Sign() <= 0 {
			return model.ErrData
		}
		if v.At.Time().Before(previous) {
			return stock.ErrEventOrder
		}
		previous = v.At.Time()
		last = *x.Number
		if i == 0 {
			if last.Cmp(*d.Open) != 0 {
				return model.ErrData
			}
			low, high = last, last
		}
		if low.Cmp(last) > 0 {
			low = last
		}
		if high.Cmp(last) < 0 {
			high = last
		}
		precision := t.Result.Meta.Precision
		if row.Meta != nil {
			precision = row.Meta.Precision
		}
		upper.observe(v.Sequence, v.At, precision, last, *d.Upper.Price)
		lower.observe(v.Sequence, v.At, precision, last, *d.Lower.Price)
	}
	if low.Cmp(*d.Low) != 0 || high.Cmp(*d.High) != 0 || last.Cmp(*d.Close) != 0 {
		return model.ErrData
	}
	d.Upper.Path, d.Lower.Path = &upper, &lower
	return nil
}
