package index

import (
	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func describeComposition(q CompositionRequest) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := scope(q.Key.Market, "day")
	s.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return s, nil
}

var membersEndpoint = guanchao.NewEndpoint[CompositionRequest, MemberSet]("index.members", describeComposition)
var weightsEndpoint = guanchao.NewEndpoint[CompositionRequest, WeightSet]("index.weights", describeComposition)
var historyEndpoint = guanchao.NewEndpoint[HistoryRequest, Composition]("index.history", func(q HistoryRequest) (guanchao.Scope, error) {
	if !q.valid() || q.WeightDay.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := scope(q.Key.Market, "day")
	s.Dates = &model.DateRange{Start: min(q.Day, q.WeightDay), End: max(q.Day, q.WeightDay)}
	return s, nil
})

// MembersEndpoint 返回成分文件查询端点。
func MembersEndpoint() *guanchao.Endpoint[CompositionRequest, MemberSet] {
	ep := *membersEndpoint
	return &ep
}

// WeightsEndpoint 返回权重快照文件查询端点。
func WeightsEndpoint() *guanchao.Endpoint[CompositionRequest, WeightSet] {
	ep := *weightsEndpoint
	return &ep
}

// HistoryEndpoint 返回跨日匹配计算端点。
func HistoryEndpoint() *guanchao.Endpoint[HistoryRequest, Composition] {
	ep := *historyEndpoint
	return &ep
}

func hasMembers(e entry) bool { return len(e.members) > 0 }

// RegisterMembers 注册名单及变更读取。
func (d *Directory) RegisterMembers(c *guanchao.Client) error {
	scopes := d.scopes("day", hasMembers)
	if len(scopes) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.Register(c, membersEndpoint, d.source, model.MethodFile, scopes, provider[CompositionRequest, MemberSet](d.Members))
}

// RegisterWeights 注册权重快照读取。
func (d *Directory) RegisterWeights(c *guanchao.Client) error {
	scopes := d.scopes("day", func(e entry) bool { return len(e.weights) > 0 })
	if len(scopes) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.Register(c, weightsEndpoint, d.source, model.MethodFile, scopes, provider[CompositionRequest, WeightSet](d.Weights))
}

// RegisterHistory 注册本地关联计算。缺少对应权重时仍能返回已确认的成分。
func (d *Directory) RegisterHistory(c *guanchao.Client) error {
	scopes := d.scopes("day", hasMembers)
	if len(scopes) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.Register(c, historyEndpoint, d.source, model.MethodCompute, scopes, provider[HistoryRequest, Composition](d.History))
}
