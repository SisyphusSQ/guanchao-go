package adjust

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math/big"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (s *Series) fromActions(ctx context.Context, q Query, in Input) error {
	rows := s.Result.Records
	if len(rows) == 1 {
		s.setPrice(q, 0, big.NewRat(1, 1))
		return nil
	}
	// 只要跨越区间内某一步才需要相应因子。首个报价已经在该日除权之后。
	start, err := rows[0].Value.Raw.Date.AddDays(1)
	if err != nil {
		return err
	}
	window := model.DateRange{Start: start, End: rows[len(rows)-1].Value.Raw.Date}
	byDate := make(map[model.Date]*Step)
	for _, d := range in.ExDates {
		if d.Date.Validate() != nil || !q.Dates.Contains(d.Date) || byDate[d.Date] != nil {
			return model.ErrInvalidRequest
		}
		if d.Previous != "" && (d.Previous.Validate() != nil || d.Previous >= d.Date) || d.Rights != nil && d.Rights.Shares.Validate() != nil {
			return model.ErrInvalidRequest
		}
		if window.Contains(d.Date) {
			byDate[d.Date] = &Step{ExDate: d.clone()}
		}
	}
	if in.Actions != nil {
		events, err := in.Actions.Events(ctx, equity.EventQuery{ID: q.ID, Dates: window, AsOf: q.AsOf, By: equity.ExDate})
		if events.Completeness == "" {
			return err
		}
		s.ActionSource = &events.Meta
		if events.Completeness == model.NotCovered {
			fail(&s.Result, q.ID, q.Dates, "actions", err)
			return nil
		}
		for _, r := range events.Records {
			e := r.Value
			step := byDate[e.Date]
			if step == nil {
				step = &Step{ExDate: ExDate{Date: e.Date}}
				byDate[e.Date] = step
			}
			step.Events = append(step.Events, e)
		}
		for _, f := range events.Failures {
			// 能定位在返回事件上的条款失败随该日处理。没有日期的冲突无法划定较小区间。
			var p *equity.PlanError
			if errors.As(f.Err, &p) && slices.ContainsFunc(events.Records, func(r model.Record[equity.Event]) bool {
				e := r.Value
				return e.Issue != "" && p.PlanID == e.PlanID && p.Version == e.Version && p.Kind == e.Action.Kind
			}) {
				continue
			}
			fail(&s.Result, q.ID, q.Dates, "actions", f.Err)
			return nil
		}
	}
	var previousEx model.Date
	for _, day := range slices.Sorted(maps.Keys(byDate)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		step := byDate[day]
		i, _ := slices.BinarySearchFunc(rows, day, func(r model.Record[Price], key model.Date) int {
			return cmp.Compare(r.Value.Raw.Date, key)
		})
		// 不能跳过区间内较近的有效收盘价，也不能在连续无报价的两个除权点复用同一前收。
		prev := rows[i-1].Value.Raw
		if step.Previous == prev.Date && prev.Date >= previousEx {
			step.PreviousClose = copyOf(prev.Close.Normalized.Number)
		}
		if err := step.calculate(prev.Close.Normalized.Currency, q.AsOf); err != nil {
			affected := q.Dates
			if day <= s.Anchor {
				affected.End, _ = day.AddDays(-1)
			} else {
				affected.Start = day
			}
			fail(&s.Result, q.ID, affected, "ex_date", err)
		}
		s.Steps = append(s.Steps, *step)
		previousEx = day
	}
	return s.applySteps(ctx, q)
}

// 每个缺失的除权因子切断一段可复算区间。只对与锚点之间没有断点的报价计算比例。
func (s *Series) applySteps(ctx context.Context, q Query) error {
	start, end := q.Dates.Start, q.Dates.End
	base := big.NewRat(1, 1)
	for _, step := range s.Steps {
		if step.Multiplier == nil {
			if step.Date <= s.Anchor {
				start = step.Date
				base.SetInt64(1)
			} else {
				end, _ = step.Date.AddDays(-1)
				break
			}
		} else if step.Date <= s.Anchor {
			base.Mul(base, step.Multiplier)
		}
	}
	ratio := new(big.Rat).Inv(base)
	i := 0
	for j, row := range s.Result.Records {
		if err := ctx.Err(); err != nil {
			return err
		}
		day := row.Value.Raw.Date
		if day < start || day > end {
			continue
		}
		for i < len(s.Steps) && s.Steps[i].Date <= day {
			step := s.Steps[i]
			if step.Date > start {
				ratio.Mul(ratio, step.Multiplier)
			}
			i++
		}
		s.setPrice(q, j, ratio)
	}
	return nil
}
