package disclosure

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// HistoryQuery 以已核证券与任一渠道或跨源版本回查公告。Dates 须含希望查到的
// 原公告及后续动作。Venue 留空核对三地，不按标题、类别或版本号排序推断版本关系。
type HistoryQuery struct {
	Security  security.ID
	Reference content.ID
	Dates     model.DateRange
	Venue     model.Venue
	AsOf      time.Time
}

// Action 是已核对的一次直接后继动作，ID 可定位到本批另一行。
// 补充、更正、更新不自动视为替代或撤回。
type Action struct {
	ID    content.ID
	Event Event
}

// Revision 在 Sources 中保留每个可见动作的来源、时间、原因和原始 Parent。
// Previous 仅在本批内能确认指向时填写。Next 仅含已见的直接后继。
// 不能以 Next 为空推断公告在其他时段或渠道没有变化。
type Revision struct {
	Item
	Previous content.ID
	Next     []Action
}

type historyNode struct {
	parent   int
	children []int
	issue    error
}

// versionOwners 在同一证券的可见条目中按签发版本及各渠道原号定位。
// 跨条目复用的编号标为 -1，不能据此确认上版。
type versionOwners map[content.ID]int

func (owners versionOwners) add(i int, item Item, ambiguous []bool) {
	bind := func(id content.ID) {
		if n, ok := owners[id]; ok && n != i {
			if n >= 0 {
				ambiguous[n] = true
			}
			ambiguous[i] = true
			owners[id] = -1
			return
		}
		owners[id] = i
	}
	bind(item.ID)
	for _, source := range item.Sources {
		bind(source.Origin.ID)
	}
}

// History 按显式版本引用双向追溯。排序沿用 Notices 的索引日与稳定键。
// 看不到旧版、时序矛盾、循环或编号歧义时，不建立相应版本边，保留可核的独立记录与失败范围。
func (idx *Index) History(ctx context.Context, q HistoryQuery) (model.Result[Revision], error) {
	if q.Reference.Validate() != nil {
		return model.Result[Revision]{}, model.ErrInvalidRequest
	}
	r, err := idx.StockNotices(ctx, Query{Security: q.Security, Venue: q.Venue, Dates: q.Dates, AsOf: q.AsOf})
	if err != nil && r.Completeness != model.Partial {
		return model.Result[Revision]{}, err
	}
	out := model.Result[Revision]{Meta: r.Meta, Completeness: r.Completeness, Failures: r.Failures}
	rows := r.Records
	owners := versionOwners{}
	ambiguous := make([]bool, len(rows))
	for i, row := range rows {
		owners.add(i, row.Value.Item, ambiguous)
	}
	var queue []int
	if i, ok := owners[q.Reference]; ok {
		if i < 0 {
			return model.Result[Revision]{}, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		queue = append(queue, i)
	}
	nodes := make([]historyNode, len(rows))
	for i, row := range rows {
		nodes[i].parent = -1
		it := row.Value.Item
		if it.Event == Original || it.Parent == (content.ID{}) {
			continue
		}
		p, ok := owners[it.Parent]
		switch {
		case !ok:
			nodes[i].issue = ErrUnlinked
			if it.Parent == q.Reference {
				queue = append(queue, i)
			}
		case p < 0:
			nodes[i].issue = guanchao.ErrKeyConflict
		default:
			nodes[i].parent = p
			nodes[p].children = append(nodes[p].children, i)
			if !afterParent(rows[p].Value.Item, it, q.AsOf) {
				nodes[i].issue = model.ErrInvalidTime
			}
		}
	}
	markCycles(nodes)
	// 即便从唯一渠道编号进入，也不能把有多个归属的版本号作为互查凭据。
	for i, p := range nodes {
		if ambiguous[i] || p.parent >= 0 && ambiguous[p.parent] {
			nodes[i].issue = guanchao.ErrKeyConflict
		}
	}
	seen := make([]bool, len(nodes))
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return model.Result[Revision]{}, err
		}
		i := queue[0]
		queue = queue[1:]
		if seen[i] {
			continue
		}
		seen[i] = true
		if p := nodes[i].parent; p >= 0 {
			queue = append(queue, p)
		}
		queue = append(queue, nodes[i].children...)
	}
	for i, node := range nodes {
		if !seen[i] {
			continue
		}
		v := Revision{Item: rows[i].Value.Item}
		if node.issue != nil {
			kind := model.ErrData
			if errors.Is(node.issue, ErrUnlinked) {
				kind = model.ErrNotCovered
			}
			out.Completeness = model.Partial
			out.Failures = append(out.Failures, model.Failure{Object: "parent", Instrument: &v.Sources[0].Instrument,
				Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: v.Day, End: v.Day}}, Err: model.NewError(kind, node.issue)})
		} else if node.parent >= 0 {
			v.Previous = rows[node.parent].Value.ID
		}
		for _, child := range node.children {
			if nodes[child].issue == nil {
				next := rows[child].Value
				v.Next = append(v.Next, Action{ID: next.ID, Event: next.Event})
			}
		}
		out.Records = append(out.Records, model.Record[Revision]{Value: v, Meta: rows[i].Meta})
	}
	return out, out.Err()
}

// 对照实际引用的渠道时间。引用跨源身份时，只要已有一条可见原始发布
// 与后续动作的时序相容，其他渠道更晚转载不妨碍该关系。
func afterParent(parent, child Item, asOf time.Time) bool {
	for _, update := range child.Sources {
		if update.Parent == (content.ID{}) {
			continue
		}
		valid := false
		for _, prior := range parent.Sources {
			if parent.ID != update.Parent && prior.Origin.ID != update.Parent {
				continue
			}
			v := model.VersionTimes{Published: prior.Origin.Published, Revised: &update.Origin.Published}
			if visible, err := v.VisibleAt(asOf); visible && err == nil {
				valid = true
				break
			}
		}
		if !valid {
			return false
		}
	}
	return true
}

// 每版至多指向一个前身。逐条迭代标记环内的边，避免递归遍历长链。
func markCycles(nodes []historyNode) {
	const (
		visiting = 1
		done     = 2
	)
	state := make([]byte, len(nodes))
	for start := range nodes {
		i := start
		for i >= 0 && state[i] == 0 {
			state[i] = visiting
			i = nodes[i].parent
		}
		if i >= 0 && state[i] == visiting {
			nodes[i].issue = model.ErrVersionConflict
			for k := nodes[i].parent; k != i; k = nodes[k].parent {
				nodes[k].issue = model.ErrVersionConflict
			}
		}
		for i = start; i >= 0 && state[i] == visiting; i = nodes[i].parent {
			state[i] = done
		}
	}
}
