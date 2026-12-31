package security

import (
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var warningEndpoint = guanchao.NewEndpoint[HistoryQuery, WarningState]("security.warning_events", HistoryQuery.describe)

// WarningEndpoint 按项目查询已证实的两类风险警示，保留当日和此前结束的事项。
// RiskEndpoint 读取历史资料直接给出的组合状态，两者不共用登记。
func WarningEndpoint() *guanchao.Endpoint[HistoryQuery, WarningState] {
	ep := *warningEndpoint
	return &ep
}

// Register 为本机登记自备警示事项的查询。
func (b *WarningBook) Register(c *guanchao.Client) error {
	return b.RegisterFor(c, guanchao.Local)
}

// RegisterFor 按本库有警示依据的场所登记已获准的用途。
// 结果包含原报状态、公告编号和取得时刻。使用许可不同时应分别建库。
func (b *WarningBook) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	seen := make(map[Scope]bool)
	for k := range b.rows {
		s := k.scope
		if !seen[s] {
			scopes = append(scopes, guanchao.Scope{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Granularity: "day"})
			seen[s] = true
		}
	}
	return guanchao.RegisterFor(c, warningEndpoint, b.source, model.MethodCompute, scopes, stockProvider[HistoryQuery, WarningState](b.lookup), env)
}
