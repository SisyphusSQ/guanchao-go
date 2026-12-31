package flow

import (
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func holderShare(v *model.Value) (*model.Conversion, error) {
	c, err := convert(v, "", false)
	if err != nil {
		return nil, err
	}
	if n := number(c); n != nil && !n.Rat().IsInt() {
		return nil, model.ErrInvalidValue
	}
	return c, nil
}

func holderQuotient(n, d *model.Decimal) (*model.Decimal, error) {
	if n == nil || d == nil || d.Sign() == 0 {
		return nil, nil
	}
	v, err := n.Quo(*d, 8, model.RoundHalfAway)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (p *HolderPeriod) normalize(e HolderEdition) error {
	capital, err := holderShare(e.Capital)
	if err != nil {
		return err
	}
	p.Capital = capital
	base := number(capital)
	if e.Table == HolderCounts {
		if len(e.Positions) > 0 || e.Depth != 0 || e.Count != nil && *e.Count < 0 {
			return model.ErrInvalidValue
		}
		if e.Count != nil && e.Scope.Basis == e.Scope.Shares {
			count := model.DecimalFromInt(*e.Count)
			p.Average, err = holderQuotient(base, &count)
		}
		return err
	}
	if e.Count != nil || e.Depth < 0 {
		return model.ErrInvalidValue
	}
	if e.Scope.Basis == (SharePool{}) {
		base = nil
	}
	var ranks []int
	var positions []HolderPosition
	for _, line := range e.Positions {
		if line.Rank < 0 || e.Depth > 0 && (e.Complete && line.Rank == 0 || line.Rank > e.Depth) ||
			strings.TrimSpace(line.Subject.ID) != line.Subject.ID {
			return model.ErrInvalidValue
		}
		if e.Complete && e.Depth > 0 {
			ranks = append(ranks, line.Rank)
		}
		h := HolderPosition{Raw: line}
		h.Shares, err = holderShare(line.Shares)
		if err != nil {
			return err
		}
		if line.Ratio != nil {
			ratio, err := line.Ratio.Convert(model.UnitRatio, nil)
			if err != nil {
				return err
			}
			if n := ratio.Normalized.Number; n != nil && (n.Sign() < 0 || n.Cmp(model.DecimalFromInt(1)) > 0) {
				return model.ErrInvalidValue
			}
			h.Ratio = &ratio
		}
		h.CalculatedRatio, err = holderQuotient(number(h.Shares), base)
		if err != nil {
			return err
		}
		positions = append(positions, h)
	}
	if e.Complete && e.Depth > 0 {
		// 并列可能占用名次。校验缺行不重排原表，也不把并列项截到 N 行。
		if len(ranks) < e.Depth {
			return model.ErrInvalidValue
		}
		slices.Sort(ranks)
		for i, rank := range ranks {
			if rank > i+1 {
				return model.ErrInvalidValue
			}
		}
	}
	p.Positions = positions
	return nil
}

func (r *HolderReport) compareCounts() error {
	now, prev := r.Current.Selected.Value.Count, r.Previous.Selected.Value.Count
	if now == nil || prev == nil {
		return nil
	}
	delta := *now - *prev
	r.CountDelta = &delta
	n, d := model.DecimalFromInt(delta), model.DecimalFromInt(*prev)
	var err error
	r.CountGrowth, err = holderQuotient(&n, &d)
	return err
}

// 只索引稳定标识。同一标识出现多行可能对应不同产品、账户或摘录重复，不合并。
func holderIndex(rows []HolderPosition) (map[string]*HolderPosition, bool) {
	index := make(map[string]*HolderPosition)
	identified := true
	for i, p := range rows {
		id := p.Raw.Subject.ID
		if _, exists := index[id]; id == "" || exists {
			identified = false
			index[id] = nil
		} else {
			index[id] = &rows[i]
		}
	}
	return index, identified
}

func (r *HolderReport) comparePositions() error {
	now, prev := r.Current.Selected.Value, r.Previous.Selected.Value
	ranked := now.Complete && prev.Complete && now.Depth > 0 && now.Depth == prev.Depth
	after, knownAfter := holderIndex(r.Current.Positions)
	before, knownBefore := holderIndex(r.Previous.Positions)
	matched := make(map[string]bool)
	for i := range r.Current.Positions {
		a := &r.Current.Positions[i]
		id := a.Raw.Subject.ID
		b, found := before[id]
		change := PositionChange{After: a, Status: HoldingUnresolved}
		switch {
		case after[id] == nil:
		case b != nil && b.Raw.Nominee == a.Raw.Nominee:
			change.Before = b
			if err := change.calculate(now.Scope.Basis != (SharePool{})); err != nil {
				return err
			}
			matched[id] = true
		case !found && ranked && knownBefore:
			change.Status = NewlyListed
		}
		r.Changes = append(r.Changes, change)
	}
	for i := range r.Previous.Positions {
		b := &r.Previous.Positions[i]
		id := b.Raw.Subject.ID
		if matched[id] {
			continue
		}
		change := PositionChange{Before: b, Status: HoldingUnresolved}
		if _, found := after[id]; !found && before[id] != nil && ranked && knownAfter {
			change.Status = NoLongerListed
		}
		r.Changes = append(r.Changes, change)
	}
	return nil
}

func (c *PositionChange) calculate(knownBasis bool) error {
	c.Status = HoldingMatched
	if a, b := number(c.After.Shares), number(c.Before.Shares); a != nil && b != nil {
		d, err := a.Sub(*b)
		if err != nil {
			return err
		}
		c.ShareDelta = &d
		switch d.Sign() {
		case -1:
			c.Status = HoldingReduced
		case 1:
			c.Status = HoldingIncreased
		default:
			c.Status = HoldingUnchanged
		}
	}
	if a, b := number(c.After.Ratio), number(c.Before.Ratio); knownBasis && a != nil && b != nil {
		d, err := a.Sub(*b)
		if err != nil {
			return err
		}
		c.RatioDelta = &d
	}
	return nil
}
