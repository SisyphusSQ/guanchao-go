package finance

import (
	"context"
	"errors"
	"slices"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// ErrFilingConflict 表示同版不同依据、分支更正或版本关系与实际披露次序矛盾。
var ErrFilingConflict = errors.New("conflicting financial disclosures")

func selectEdition(q FilingQuery, rows []Filing) (*Filing, error) {
	var visible []Filing
	var times []model.VersionTimes
	byVersion := make(map[string]int)
	covered := false
	for _, row := range rows {
		if q.Version != "" && row.Version != q.Version {
			continue
		}
		if row.Replaces == "" && q.Version == "" {
			covered = true
		}
		v := model.VersionTimes{Published: row.Published}
		if !q.Latest {
			ok, err := v.VisibleAt(q.AsOf)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		if _, exists := byVersion[row.Version]; exists {
			return nil, ErrFilingConflict
		}
		byVersion[row.Version] = len(visible)
		visible = append(visible, row)
		times = append(times, v)
	}
	if len(visible) == 0 {
		// 只有更正版时，较早的空白不能被当作尚无披露。
		// 指名尚未披露的版本与指名未收录版本一律返回未覆盖。
		if !covered {
			return nil, model.ErrNotCovered
		}
		return nil, nil
	}
	best, err := model.LatestPublished(times)
	if err != nil {
		return nil, err
	}
	if q.Version == "" {
		if err := checkChain(visible, times, byVersion, best); err != nil {
			return nil, err
		}
	}
	selected := visible[best].clone()
	if !q.Latest {
		// 采集时间不限制已披露事实的可见性，但也不暴露截止点之后的采集活动。
		selected.Collected = slices.DeleteFunc(selected.Collected, func(t model.Instant) bool { return t.Time().After(q.AsOf) })
		if len(selected.Collected) == 0 {
			selected.Collected = nil
		}
	}
	return &selected, nil
}

// 最新版必须沿 Replaces 解释全部可见版本。允许只留有连续的后几版。
// 不依赖输入顺序，也不把两份未注明更正关系的独立材料直接按时间覆盖。
func checkChain(rows []Filing, times []model.VersionTimes, byVersion map[string]int, current int) error {
	for count := 1; count <= len(rows); count++ {
		previous, ok := byVersion[rows[current].Replaces]
		if !ok {
			if count != len(rows) {
				return ErrFilingConflict
			}
			return nil
		}
		winner, err := model.LatestPublished([]model.VersionTimes{times[previous], times[current]})
		if err != nil {
			return err
		}
		if winner != 1 {
			return ErrFilingConflict
		}
		current = previous
	}
	return ErrFilingConflict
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
