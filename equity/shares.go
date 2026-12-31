package equity

import (
	"cmp"
	"context"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (c ShareCounts) normalized() (ShareCounts, error) {
	for _, v := range c.fields() {
		n, err := asShares(*v)
		if err != nil {
			return ShareCounts{}, err
		}
		*v = n
	}
	return c, nil
}

func (c ShareCounts) equal(other ShareCounts) bool {
	fields := other.fields()
	for i, v := range c.fields() {
		if v.Number.Cmp(*fields[i].Number) != 0 {
			return false
		}
	}
	return true
}

func (c *ShareCounts) add(delta ShareCounts) error {
	fields := delta.fields()
	for i, v := range c.fields() {
		n, err := v.Number.Add(*fields[i].Number)
		if err != nil {
			return err
		}
		v.Number = &n
	}
	return nil
}

func (c ShareCounts) balance(scope FloatScope) error {
	if c.ClassTotal.Number.Sign() <= 0 || c.Total.Number.Cmp(*c.ClassTotal.Number) < 0 ||
		c.Circulating.Number.Sign() < 0 || c.Restricted.Number.Sign() < 0 {
		return ErrShareBalance
	}
	parts, err := c.Circulating.Number.Add(*c.Restricted.Number)
	if err != nil {
		return err
	}
	// 自由流通可能另剔除战略持股等，不以残差反推。
	if d := parts.Cmp(*c.ClassTotal.Number); d > 0 || d < 0 && scope != FreeFloat {
		return ErrShareBalance
	}
	return nil
}

// 最新快照已经包含当日全部变动。仅将之后各日的独立净变动加入余额，
// 同日多笔先合计再核对余额，不能由输入顺序推断盘中先后。
func (s *Shares) replay(rows []CapitalChange) (CapitalChange, error) {
	slices.SortFunc(rows, func(a, b CapitalChange) int {
		if a.Mode != b.Mode {
			if a.Mode == Snapshot {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Effective, b.Effective), cmp.Compare(a.PlanID, b.PlanID))
	})
	anchor := rows[0].Effective
	for i, c := range rows {
		if c.Mode == Snapshot {
			if c.Through != "" && s.Date > c.Through {
				return c, model.ErrNotCovered
			}
			counts, err := c.ShareCounts.normalized()
			if err != nil {
				return c, err
			}
			if i > 0 && !s.ShareCounts.equal(counts) {
				return c, ErrShareBalance
			}
			s.ShareCounts = counts
		} else if c.Effective > anchor {
			delta, err := c.ShareCounts.normalized()
			if err != nil {
				return c, err
			}
			if err := s.ShareCounts.add(delta); err != nil {
				return c, err
			}
		}
		if i+1 == len(rows) || rows[i+1].Effective != c.Effective {
			if err := s.ShareCounts.balance(s.Scope); err != nil {
				return c, err
			}
		}
		s.Effective = c.Effective
		s.Evidence = append(s.Evidence, c.clone())
	}
	return CapitalChange{}, nil
}

func (b *CapitalBook) shareRows(ctx context.Context, q ShareQuery, out *model.Result[Shares]) ([]CapitalChange, error) {
	byPlan := b.changes[capitalKey{q.ID, q.Class, q.Scope}]
	var rows []CapitalChange
	var anchor model.Date
	type problem struct {
		name string
		err  error
	}
	var unresolved []problem
	for _, name := range planNames(byPlan, "") {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		versions, err := known(byPlan[name], q.AsOf)
		if err != nil {
			unresolved = append(unresolved, problem{name, err})
			continue
		}
		if len(versions) == 0 {
			continue
		}
		c := versions[len(versions)-1]
		if c.Mode == Withdrawn || c.Effective > q.Date {
			continue
		}
		if c.Mode == Snapshot {
			anchor = max(anchor, c.Effective)
		}
		rows = append(rows, c)
	}
	// 不能让新快照之前的旧争议或未来才生效的事件阻断无关日期。
	for _, p := range unresolved {
		for _, c := range byPlan[p.name] {
			if c.Effective < anchor || c.Effective > q.Date {
				continue
			}
			if visible, err := c.Published.VisibleAt(q.AsOf); visible || err != nil {
				fail(out, q.ID, p.name, "", "", p.err)
				break
			}
		}
	}
	if anchor == "" {
		return nil, nil
	}
	rows = slices.DeleteFunc(rows, func(c CapitalChange) bool { return c.Effective < anchor })
	return rows, b.checkUnlocks(ctx, q, anchor, rows, out)
}

// 已知实际解禁后，没有同口径净变动或更新的快照，旧余额无法代表解禁后的股本。
func (b *CapitalBook) checkUnlocks(ctx context.Context, q ShareQuery, anchor model.Date, rows []CapitalChange, out *model.Result[Shares]) error {
	unlocks := b.unlocks[unlockKey{q.ID, q.Class}]
	if len(unlocks) == 0 {
		return nil
	}
	changes := make(map[string]model.Date, len(rows))
	for _, row := range rows {
		changes[row.PlanID] = row.Effective
	}
	for _, name := range planNames(unlocks, "") {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !slices.ContainsFunc(unlocks[name], func(u Unlock) bool {
			if u.Stage != Implemented || u.Actual <= anchor || u.Actual > q.Date {
				return false
			}
			visible, err := u.Published.VisibleAt(q.AsOf)
			return visible || err != nil
		}) {
			continue
		}
		versions, err := known(unlocks[name], q.AsOf)
		if err != nil {
			fail(out, q.ID, name, "", "", err)
			continue
		}
		if len(versions) == 0 {
			continue
		}
		u := versions[len(versions)-1]
		if u.Stage == Implemented && u.Actual > anchor && u.Actual <= q.Date && changes[name] != u.Actual {
			fail(out, q.ID, name, u.Version, "", model.ErrNotCovered)
		}
	}
	return nil
}

// Shares 查询当时已公开且指定日已生效的股本。完整成功时只返回一条余额。
// 找不到起始快照时返回未覆盖。有冲突、断档或缺少净变动依据时不给出推测余额。
func (b *CapitalBook) Shares(ctx context.Context, q ShareQuery) (model.Result[Shares], error) {
	var out model.Result[Shares]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	request, err := q.describe()
	if err != nil {
		return out, err
	}
	out.Meta = provenance(b.source, q.ID, request.Dates)
	out.Meta.Origin = model.OriginDerived
	rows, err := b.shareRows(ctx, q, &out)
	if err != nil {
		return model.Result[Shares]{}, err
	}
	if len(out.Failures) > 0 {
		return finish(out)
	}
	if len(rows) == 0 {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	s := Shares{ShareQuery: q}
	if row, err := s.replay(rows); err != nil {
		fail(&out, q.ID, row.PlanID, row.Version, "", err)
		return finish(out)
	}
	out.Records = []model.Record[Shares]{{Value: s}}
	return finish(out)
}
