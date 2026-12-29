package finance

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// ErrFilingConflict 表示同版不同依据、分支更正或版本关系与实际披露次序矛盾。
var ErrFilingConflict = errors.New("conflicting financial disclosures")

func selectEdition(q FilingQuery, rows []Filing) (*Filing, error) {
	order, err := disclosureOrder(rows, q.AsOf, q.Version, func(f Filing) (string, string, model.Publication) {
		return f.Version, f.Replaces, f.Published
	})
	if err != nil || len(order) == 0 {
		return nil, err
	}
	selected := rows[order[len(order)-1]].clone()
	if !q.Latest {
		// 采集时间不限制已披露事实的可见性，但也不暴露截止点之后的采集活动。
		selected.Collected = slices.DeleteFunc(selected.Collected, func(t model.Instant) bool { return t.Time().After(q.AsOf) })
		if len(selected.Collected) == 0 {
			selected.Collected = nil
		}
	}
	return &selected, nil
}

// disclosureOrder 仅排序截至查询时已经公开的版本。只有显式要求最新时才传零时刻。
// 所有可见版本都必须属于同一条更正链，不能按输入顺序覆盖。
func disclosureOrder[T any](rows []T, asOf time.Time, only string, info func(T) (string, string, model.Publication)) ([]int, error) {
	var indices []int
	var times []model.VersionTimes
	byVersion := make(map[string]int)
	covered := false
	for i, row := range rows {
		version, replaces, pub := info(row)
		if only != "" && version != only {
			continue
		}
		if only == "" && replaces == "" {
			covered = true
		}
		if !asOf.IsZero() {
			ok, err := pub.VisibleAt(asOf)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		if _, exists := byVersion[version]; exists {
			return nil, ErrFilingConflict
		}
		byVersion[version] = len(indices)
		indices = append(indices, i)
		times = append(times, model.VersionTimes{Published: pub})
	}
	if len(indices) == 0 {
		// 指名未收录版本与尚未披露的版本不作区别。仅有更正版不能证明更早覆盖。
		if !covered {
			return nil, model.ErrNotCovered
		}
		return nil, nil
	}
	best, err := model.LatestPublished(times)
	if err != nil {
		return nil, err
	}
	order := make([]int, 0, len(indices))
	for len(order) < len(indices) {
		order = append(order, indices[best])
		_, replaces, _ := info(rows[indices[best]])
		previous, ok := byVersion[replaces]
		if !ok {
			if len(order) != len(indices) {
				return nil, ErrFilingConflict
			}
			slices.Reverse(order)
			return order, nil
		}
		winner, err := model.LatestPublished([]model.VersionTimes{times[previous], times[best]})
		if err != nil {
			return nil, err
		}
		if winner != 1 {
			return nil, ErrFilingConflict
		}
		best = previous
	}
	return nil, ErrFilingConflict
}

var versions = guanchao.NewEndpoint[FilingQuery, Filing]("finance.versions", FilingQuery.describe)

// FilingEndpoint 返回财报版本端点，注册与查询共用此定义。
func FilingEndpoint() *guanchao.Endpoint[FilingQuery, Filing] {
	ep := *versions
	return &ep
}

// Register 把索引中实际存在的市场、场所及资产组合注册为本地自有来源。
// 某期某表是否有记录，仍由查询结果说明。
func (idx *Index) Register(client *guanchao.Client) error {
	return guanchao.Register(client, FilingEndpoint(), idx.source, model.MethodCustom, idx.scopes(), idx)
}

func (idx *Index) scopes() []guanchao.Scope {
	seen := make(map[guanchao.Scope]bool)
	var scopes []guanchao.Scope
	for key := range idx.rows {
		scope := key.report.scope()
		scope.Dates = nil
		if !seen[scope] {
			scopes = append(scopes, scope)
			seen[scope] = true
		}
	}
	return scopes
}

// FetchPage 按显式报告条件查询一页。没有下一页。
func (idx *Index) FetchPage(ctx context.Context, q FilingQuery, cursor string) (guanchao.Page[Filing], error) {
	if cursor != "" {
		return guanchao.Page[Filing]{}, model.ErrInvalidRequest
	}
	r, err := idx.Lookup(ctx, q)
	if r.Completeness != "" {
		err = nil
	} // 客户端从结果中汇总失败原因。
	return guanchao.Page[Filing]{Result: r}, err
}
