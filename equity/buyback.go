package equity

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// Buyback 是一个回购方案下的计划公告、进度或最终结果。
type Buyback struct {
	Trade
	Purpose string `json:",omitempty"`
}

// BuybackProgress 保留原公告。Change 是与同一方案前一份累计公告相比增加的股数和金额。
// Base 保留差分基准版本及截止日。没有可比数据时不填差额，首份累计数不视为单笔成交。
type BuybackProgress struct {
	Buyback
	Base   *Notice    `json:",omitempty"`
	Change *Execution `json:",omitempty"`
}

func (b Buyback) clone() Buyback {
	b.Trade = b.Trade.clone()
	return b
}

func (b Buyback) holderID() string { return "" }

func (b *BuybackProgress) compare(prev Buyback) error {
	change := new(Execution)
	var err error
	change.Shares, err = increase(prev.Cumulative.Shares, b.Cumulative.Shares, model.UnitShare)
	if err != nil {
		return err
	}
	if b.AmountBasis != "" && b.AmountBasis == prev.AmountBasis {
		change.Amount, err = increase(prev.Cumulative.Amount, b.Cumulative.Amount, model.UnitCurrency)
		if err != nil {
			return err
		}
	}
	if change.Shares == nil && change.Amount == nil {
		return nil
	}
	if prev.Cutoff == b.Cutoff {
		// 同日重复累计没有可分割的期间，值不同也无法推断哪一份在先。
		for _, v := range []*model.Value{change.Shares, change.Amount} {
			if v != nil && v.Number.Sign() != 0 {
				return ErrPlanConflict
			}
		}
		return nil
	}
	n := prev.Notice
	n.Disclosure = n.Disclosure.clone()
	b.Base, b.Change = &n, change
	return nil
}

// Buybacks 按方案独立比较可见的有效累计公告。查询窗口左侧的上一期仍可作差分基准。
// 计划、公告历史、本次成交和累计数都不会参与重复求和。
func (b *OwnershipBook) Buybacks(ctx context.Context, q OwnershipQuery) (model.Result[BuybackProgress], error) {
	var out model.Result[BuybackProgress]
	if q.HolderID != "" {
		return out, model.ErrInvalidRequest
	}
	rows, err := selectNotices(ctx, b.source, b.buybacks, q, &out)
	if err != nil {
		return out, err
	}
	previous := make(map[string]Buyback)
	for len(rows) > 0 {
		row := rows[0]
		if q.View != Executions {
			appendOwnership(&out, BuybackProgress{Buyback: row}, false)
			rows = rows[1:]
			continue
		}
		// 同方案、同日累计作为一组核对。发生冲突时整组不能作差或充当下期基准。
		n := 1
		for n < len(rows) && rows[n].PlanID == row.PlanID && rows[n].Cutoff == row.Cutoff {
			n++
		}
		group := rows[:n]
		rows = rows[n:]
		i, err := uniqueReport(group)
		var report BuybackProgress
		if err == nil && i >= 0 {
			report.Buyback = group[i]
			if prev, ok := previous[row.PlanID]; ok {
				err = report.compare(prev)
			}
			previous[row.PlanID] = group[i]
		}
		if err != nil {
			reportFailure(&out, q.ID, group[i].failure(err))
			delete(previous, row.PlanID)
		}
		if row.Cutoff < q.Dates.Start {
			continue
		}
		for j, item := range group {
			if item.Current == nil && item.Cumulative == nil {
				reportFailure(&out, q.ID, item.failure(model.ErrNotCovered))
			}
			if j == i && report.Change != nil {
				appendOwnership(&out, report, true)
			} else {
				appendOwnership(&out, BuybackProgress{Buyback: item}, false)
			}
		}
	}
	return finish(out)
}

func uniqueReport(group []Buyback) (int, error) {
	index := -1
	for i, row := range group {
		if row.Cumulative == nil {
			continue
		}
		if index < 0 {
			index = i
			continue
		}
		next := BuybackProgress{Buyback: row}
		if err := next.compare(group[index]); err != nil {
			return i, err
		}
	}
	return index, nil
}
