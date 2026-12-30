// Package ranking 按精确数值复算板块竞争名次。
package ranking

import (
	"math/big"
	"slices"
)

// Entry 引用要写入的本地名次，保留来源显示顺序。
type Entry struct {
	Score *big.Rat
	Rank  *int
}

// Descending 降序竞争排名，比较未舍入的分数。只重排局部索引，不改变板块、成员的稳定顺序。
func Descending(entries []Entry) {
	slices.SortFunc(entries, func(a, b Entry) int { return b.Score.Cmp(a.Score) })
	for i, e := range entries {
		if i > 0 && e.Score.Cmp(entries[i-1].Score) == 0 {
			*e.Rank = *entries[i-1].Rank
		} else {
			*e.Rank = i + 1
		}
	}
}
