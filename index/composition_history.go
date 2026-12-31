package index

import (
	"context"
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// HistoryRequest 独立给出成员生效查询日 Day 与权重快照日 WeightDay。
// 二者共享同一指数完整身份和信息截止时刻，不做最近日期匹配。
type HistoryRequest struct {
	CompositionRequest
	WeightDay model.Date
}

// Position 中 Weight 为 nil 表示没有唯一、可用的权重，绝非自动补零。
type Position struct {
	Member Member
	Weight *Weight
}

// Composition 同时显示两套日期和匹配结果，额外权重单列，不能作为成分变更依据。
type Composition struct {
	Key                  Key
	MemberDay, WeightDay model.Date
	Applied              []AppliedFile
	WeightInfo           *FileInfo
	WeightRows           int
	Positions            []Position
	ExtraWeights         []Weight
	Issues               []Issue
	WeightDenominator    string `json:",omitempty"`
}

// History 按独立日期还原两份资料，并以证券目录的跨期身份匹配。
// 没有可用名单时不从权重猜成员，单独读取权重请用 Weights。
func (d *Directory) History(ctx context.Context, q HistoryRequest) (model.Result[Composition], error) {
	if q.WeightDay.Validate() != nil {
		return model.Result[Composition]{}, model.ErrInvalidRequest
	}
	first, last := min(q.Day, q.WeightDay), max(q.Day, q.WeightDay)
	meta := d.meta(q.Key.Market, first, last)
	meta.Origin, meta.Method = model.OriginDerived, model.MethodCompute
	m, err := d.memberSet(ctx, q.CompositionRequest)
	if err != nil {
		return unavailable[Composition](meta, err)
	}
	wq := q.CompositionRequest
	wq.Day = q.WeightDay
	w, weightErr := d.weightSet(ctx, wq)
	if errors.Is(weightErr, context.Canceled) || errors.Is(weightErr, context.DeadlineExceeded) {
		return model.Result[Composition]{}, weightErr
	}
	result := model.Result[Composition]{Meta: meta}
	view := Composition{Key: q.Key, MemberDay: q.Day, WeightDay: q.WeightDay, Applied: m.Applied}
	issue := func(item Issue, object string, when model.Date) {
		view.Issues = append(view.Issues, item)
		fail(&result, when, object+"."+string(item.Problem), item.Problem)
	}
	for _, item := range m.Issues {
		issue(item, "index.members", q.Day)
	}
	byID := map[security.ID]Weight{}
	if weightErr != nil {
		fail(&result, q.WeightDay, "index.weights", weightErr)
	} else {
		view.WeightInfo = &w.FileInfo
		view.WeightRows = w.Rows
		view.WeightDenominator = w.Denominator
		for _, item := range w.Issues {
			issue(item, "index.weights", q.WeightDay)
		}
		for _, item := range w.Weights {
			byID[item.ID] = item
		}
	}
	for _, member := range m.Members {
		p := Position{Member: member}
		if weight, ok := byID[member.ID]; ok && member.Instrument.Market == weight.Instrument.Market && member.Instrument.Asset == weight.Instrument.Asset {
			p.Weight = &weight
			delete(byID, member.ID)
		} else if weightErr == nil {
			issue(Issue{Problem: MissingWeight, Day: q.WeightDay, Security: member.Raw}, "index.history", q.WeightDay)
		}
		view.Positions = append(view.Positions, p)
	}
	for _, weight := range w.Weights {
		if _, ok := byID[weight.ID]; ok {
			view.ExtraWeights = append(view.ExtraWeights, weight)
			issue(Issue{Problem: MissingMember, Day: q.Day, Security: weight.Raw}, "index.history", q.Day)
		}
	}
	result.Records = []model.Record[Composition]{{Value: view}}
	return finish(result)
}
