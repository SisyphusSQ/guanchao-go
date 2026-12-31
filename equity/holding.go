package equity

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Direction 是公告中的持股变动方向，不表示账户资金流。
type Direction string

const (
	Increase Direction = "increase" // 增持。
	Decrease Direction = "decrease" // 减持。
)

// Position 是逐笔或区间前后的持股存量，比例与股数独立保留。
type Position struct {
	Shares *model.Value `json:",omitempty"`
	Ratios []Proportion `json:",omitempty"`
}

// HoldingChange 记录一次股东增减持披露。Before 和 After 与本次 Current 覆盖同一区间。
// 只有累计进度时可以只填 Cumulative，不用它代替本次增减持。
type HoldingChange struct {
	Trade
	Holder Holder
	// Role 保留原披露中的股东或高管身份，不能代替稳定的 Holder.ID。
	Role      string `json:",omitempty"`
	Direction Direction
	Before    Position
	After     Position
}

func (p Position) clone() Position {
	return Position{Shares: valueCopy(p.Shares), Ratios: copyRatios(p.Ratios)}
}

func (h HoldingChange) clone() HoldingChange {
	h.Trade = h.Trade.clone()
	h.Before = h.Before.clone()
	h.After = h.After.clone()
	return h
}

func (r HoldingChange) withCollected(t model.Instant) HoldingChange { r.Collected = t; return r }

func (h HoldingChange) holderID() string { return h.Holder.ID }

func (h HoldingChange) validate() error {
	if err := h.Trade.validate(); err != nil {
		return err
	}
	if h.Withdrawn {
		if h.Before.Shares != nil || h.After.Shares != nil || len(h.Before.Ratios)+len(h.After.Ratios) != 0 {
			return model.ErrInvalidRequest
		}
		return nil
	}
	if h.Direction != Increase && h.Direction != Decrease {
		return model.ErrInvalidRequest
	}
	for _, p := range []Position{h.Before, h.After} {
		if _, err := measure(p.Shares, model.UnitShare); err != nil {
			return err
		}
		if err := checkRatios(p.Ratios); err != nil {
			return err
		}
	}
	return nil
}

// 原始字段已经在建库时检查过。只核对同一记录中的证据，不用同名股东的上次余额补值。
func (h HoldingChange) reconcile() error {
	before, after := h.Before.Shares, h.After.Shares
	if h.Direction == Decrease {
		before, after = after, before
	}
	delta, err := increase(before, after, model.UnitShare)
	if err != nil || delta == nil || h.Current == nil {
		return err
	}
	current, err := measure(h.Current.Shares, model.UnitShare)
	if err != nil {
		return err
	}
	if current != nil && delta.Number.Cmp(*current.Number) != 0 {
		return ErrShareBalance
	}
	return nil
}

// Holdings 按稳定记录号保留同一主体的各笔交易。前后持股与方向或本次股数不符时，
// 返回原始记录及相应失败，不重写余额，也不根据持股比例推测数量。
func (b *OwnershipBook) Holdings(ctx context.Context, q OwnershipQuery) (model.Result[HoldingChange], error) {
	var out model.Result[HoldingChange]
	rows, err := selectNotices(ctx, b.source, b.holdings, q, &out, nil)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		if q.View == Executions {
			if row.Cutoff < q.Dates.Start {
				continue
			}
			if err := row.reconcile(); err != nil {
				reportFailure(&out, q.ID, row.failure(err))
			}
		}
		appendOwnership(&out, row, false)
	}
	return finish(out)
}
