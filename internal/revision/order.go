package revision

import (
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Order 仅排序截至查询时已经公开的版本。只有显式要求最新时才传零时刻。
// 所有可见版本都必须属于同一条更正链，不能按输入顺序覆盖。
func Order[T any](rows []T, asOf time.Time, only string, conflict error, info func(T) (string, string, model.Publication)) ([]int, error) {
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
			return nil, conflict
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
				return nil, conflict
			}
			slices.Reverse(order)
			return order, nil
		}
		winner, err := model.LatestPublished([]model.VersionTimes{times[previous], times[best]})
		if err != nil {
			return nil, err
		}
		if winner != 1 {
			return nil, conflict
		}
		best = previous
	}
	return nil, conflict
}
