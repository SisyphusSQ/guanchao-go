package sfc

import (
	"strconv"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Change 记录本次新见或同号有变化的通函索引。Previous 为空只表示前次未见。
// 同号变化不能证明修订、替代或废止。
type Change struct {
	Current  Circular
	Previous *Circular `json:",omitempty"`
}

// 只接受同一产品的完整原始订阅，不能用筛出的部分记录代表整个窗口。
func index(r model.Result[Circular]) (map[string]Circular, error) {
	if err := r.Err(); err != nil {
		return nil, err
	}
	m := r.Meta
	if m.Source != Source || m.Origin != model.OriginRaw || m.Method != model.MethodOnline || m.Coverage != (model.Coverage{Market: scope.Market}) ||
		m.Precision != model.PrecisionSecond || m.Collected == nil || len(r.Records) == 0 {
		return nil, model.ErrInvalidResult
	}
	byID := make(map[string]Circular, len(r.Records))
	for i, row := range r.Records {
		v := row.Value
		if v.Count != len(r.Records) {
			return nil, model.NewError(model.ErrNotCovered, gc.ErrTruncated)
		}
		if _, found := byID[v.Reference]; found {
			return nil, gc.ErrKeyConflict
		}
		at, err := v.publication(m.Collected.Time())
		if err != nil || at.String() != v.Published.String() || row.Meta != nil ||
			i > 0 && compare(r.Records[i-1].Value, v) >= 0 {
			return nil, model.ErrInvalidResult
		}
		byID[v.Reference] = v
	}
	return byID, nil
}

// Changes 比较两份获准使用的当期订阅，按本次的发布时间和编号返回差异，不联网。
// 无交集或重叠窗口中有旧编号缺失时，仍交付已观察到的差异并报告缺口。
// 早于本次首项的旧编号可能已滚出窗口，不据此判断撤回。仅成功处理后才替换基准。
func Changes(before, after model.Result[Circular]) (model.Result[Change], error) {
	var out model.Result[Change]
	old, err := index(before)
	if err != nil {
		return out, err
	}
	current, err := index(after)
	if err != nil {
		return out, err
	}
	collected := *after.Meta.Collected
	if collected.Time().Before(before.Meta.Collected.Time()) {
		return out, model.ErrInvalidTime
	}
	out.Meta = model.Provenance{Source: Source, Origin: model.OriginDerived, Method: model.MethodCompute, Precision: model.PrecisionSecond, Coverage: after.Meta.Coverage, Collected: &collected}
	out.Completeness = model.Complete
	overlap := 0
	for _, row := range after.Records {
		v := row.Value
		change := Change{Current: v}
		if prev, ok := old[v.Reference]; ok {
			overlap++
			if v.Title == prev.Title && v.Link == prev.Link && v.PubDate == prev.PubDate {
				continue
			}
			change.Previous = &prev
		}
		out.Records = append(out.Records, model.Record[Change]{Value: change})
	}
	if collected.Time().Equal(before.Meta.Collected.Time()) && (len(out.Records) != 0 || len(old) != len(current)) {
		return model.Result[Change]{}, gc.ErrSnapshotChanged
	}
	gap := func(name string, cause error) {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Object: name, Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, cause)})
	}
	if overlap == 0 {
		gap("window", gc.ErrTruncated)
	} else {
		start := after.Records[0].Value.Published.Time()
		for i, row := range before.Records {
			if _, ok := current[row.Value.Reference]; !ok && !row.Value.Published.Time().Before(start) {
				gap("previous."+strconv.Itoa(i+1), gc.ErrSnapshotChanged)
			}
		}
	}
	return out, out.Err()
}
