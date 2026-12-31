package equity

import (
	"context"
	"errors"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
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

func (r Buyback) withCollected(t model.Instant) Buyback { r.Collected = t; return r }

func (b Buyback) holderID() string { return "" }

// buybackGroup 保留同日唯一的差分依据。其他口径的累计金额只用来核对相邻两期。
type buybackGroup struct {
	report  Buyback
	amounts map[string]*model.Value
}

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
	n := prev.Notice
	n.Disclosure = n.Disclosure.clone()
	b.Base, b.Change = &n, change
	return nil
}

// ErrBuybackInterrupted 表示两个累计时点间有延期、终止或已撤回的披露。
var ErrBuybackInterrupted = errors.New("buyback disclosures are not continuous")

// Buybacks 按方案独立比较可见的有效累计公告。查询窗口左侧的上一期仍可作差分基准。
// 计划、公告历史、本次成交和累计数都不会参与重复求和。
func (b *OwnershipBook) Buybacks(ctx context.Context, q OwnershipQuery) (model.Result[BuybackProgress], error) {
	var out model.Result[BuybackProgress]
	if q.HolderID != "" {
		return out, model.ErrInvalidRequest
	}
	var cuts *breaks[Buyback]
	if q.View == Executions {
		cuts = &breaks[Buyback]{days: make(map[string][]model.Date), matches: func(v Buyback) bool { return v.Withdrawn || v.Stage == Postponed || v.Stage == Cancelled }}
	}
	rows, err := selectNotices(ctx, b.source, b.buybacks, q, &out, cuts)
	if err != nil {
		return out, err
	}
	previous := make(map[string]buybackGroup)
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
		prev, hasPrevious := previous[row.PlanID]
		var current buybackGroup
		if hasPrevious && slices.ContainsFunc(cuts.days[row.PlanID], func(day model.Date) bool {
			return day == "" || prev.report.Cutoff <= day && day <= row.Cutoff
		}) {
			if row.Cutoff >= q.Dates.Start && slices.ContainsFunc(group, func(r Buyback) bool { return r.Cumulative != nil }) {
				reportFailure(&out, q.ID, row.failure(ErrBuybackInterrupted))
			}
			prev, hasPrevious = buybackGroup{}, false
		}
		i, err := current.selectReport(group, prev)
		var report BuybackProgress
		if err == nil && i >= 0 {
			current.report = group[i]
			report.Buyback = current.report
			if hasPrevious {
				err = report.compare(prev.report)
			}
		}
		if err != nil {
			reportFailure(&out, q.ID, group[i].failure(err))
			delete(previous, row.PlanID)
		} else if i >= 0 {
			previous[row.PlanID] = current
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

func (g *buybackGroup) selectReport(group []Buyback, previous buybackGroup) (int, error) {
	// 同日逐字段核对。首份公告可能缺股数，或者金额与后续公告费用口径不同。
	var shares *model.Value
	g.amounts = make(map[string]*model.Value)
	first, withShares, withAmount, both := -1, -1, -1, -1
	for i, row := range group {
		if row.Cumulative == nil {
			continue
		}
		if first < 0 {
			first = i
		}
		count, err := measure(row.Cumulative.Shares, model.UnitShare)
		if err != nil {
			return i, err
		}
		if count != nil {
			if shares == nil {
				shares, withShares = count, i
			} else if shares.Number.Cmp(*count.Number) != 0 {
				return i, ErrPlanConflict
			}
		}
		if row.AmountBasis == "" {
			continue
		}
		amount, err := measure(row.Cumulative.Amount, model.UnitCurrency)
		if err != nil {
			return i, err
		}
		if amount == nil {
			continue
		}
		if prev := g.amounts[row.AmountBasis]; prev != nil {
			if prev.Currency != amount.Currency {
				return i, model.ErrInvalidCurrency
			}
			if prev.Number.Cmp(*amount.Number) != 0 {
				return i, ErrPlanConflict
			}
		} else {
			// 有股数时必选含股数的原报作差。金额可能有多种口径，须逐种核对。
			if prior := previous.amounts[row.AmountBasis]; prior != nil {
				if prior.Currency != amount.Currency {
					return i, model.ErrInvalidCurrency
				}
				if prior.Number.Cmp(*amount.Number) > 0 {
					return i, ErrPlanConflict
				}
			}
			g.amounts[row.AmountBasis] = amount
		}
		if withAmount < 0 {
			withAmount = i
		}
		if count != nil && both < 0 {
			both = i
		}
	}
	// 只取一份原公告作差。缺项互补时优先股数，不能合成没有出处的累计记录。
	for _, i := range []int{both, withShares, withAmount} {
		if i >= 0 {
			return i, nil
		}
	}
	return first, nil
}
