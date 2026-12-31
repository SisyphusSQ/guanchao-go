package equity

import (
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (q OwnershipQuery) describeOwnership() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	switch q.View {
	case PlanNotices, Executions, NoticeHistory:
	default:
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := scope(q.ID)
	s.Dates = &q.Dates
	return s, validateID(q.ID)
}

var (
	buybackEndpoint = guanchao.NewEndpoint[OwnershipQuery, BuybackProgress]("equity.buyback", OwnershipQuery.describeOwnership)
	holdingEndpoint = guanchao.NewEndpoint[OwnershipQuery, HoldingChange]("equity.insiders", OwnershipQuery.describeOwnership)
	pledgeEndpoint  = guanchao.NewEndpoint[OwnershipQuery, PledgePosition]("equity.pledge", OwnershipQuery.describeOwnership)
)

// BuybackEndpoint 返回回购计划与进度端点。
func BuybackEndpoint() *guanchao.Endpoint[OwnershipQuery, BuybackProgress] {
	ep := *buybackEndpoint
	return &ep
}

// HoldingEndpoint 返回股东增减持端点。
func HoldingEndpoint() *guanchao.Endpoint[OwnershipQuery, HoldingChange] {
	ep := *holdingEndpoint
	return &ep
}

// PledgeEndpoint 返回质押事件和存量端点。
func PledgeEndpoint() *guanchao.Endpoint[OwnershipQuery, PledgePosition] {
	ep := *pledgeEndpoint
	return &ep
}

func (index notices[T]) scopes() []guanchao.Scope {
	seen := make(map[model.Venue]bool)
	var scopes []guanchao.Scope
	for id := range index {
		if !seen[id.Venue] {
			scopes = append(scopes, scope(id))
			seen[id.Venue] = true
		}
	}
	return scopes
}

// RegisterBuybacks 注册本人有权使用的回购披露，资料仅在进程内查询。
func (b *OwnershipBook) RegisterBuybacks(c *guanchao.Client) error {
	return b.RegisterBuybacksFor(c, guanchao.Local)
}

// RegisterBuybacksFor 仅在持有人已核实许可的环境中注册自有回购资料。
func (b *OwnershipBook) RegisterBuybacksFor(c *guanchao.Client, env guanchao.Environment) error {
	return guanchao.RegisterFor(c, BuybackEndpoint(), b.source, model.MethodCustom, b.buybacks.scopes(), provider[OwnershipQuery, BuybackProgress](b.Buybacks), env)
}

// RegisterHoldings 注册本人有权使用的股东增减持披露，资料仅在进程内查询。
func (b *OwnershipBook) RegisterHoldings(c *guanchao.Client) error {
	return b.RegisterHoldingsFor(c, guanchao.Local)
}

// RegisterHoldingsFor 仅在持有人已核实许可的环境中注册自有增减持资料。
func (b *OwnershipBook) RegisterHoldingsFor(c *guanchao.Client, env guanchao.Environment) error {
	return guanchao.RegisterFor(c, HoldingEndpoint(), b.source, model.MethodCustom, b.holdings.scopes(), provider[OwnershipQuery, HoldingChange](b.Holdings), env)
}

// RegisterPledges 注册本人有权使用的质押事件和存量，资料仅在进程内查询。
func (b *OwnershipBook) RegisterPledges(c *guanchao.Client) error {
	return b.RegisterPledgesFor(c, guanchao.Local)
}

// RegisterPledgesFor 仅在持有人已核实许可的环境中注册自有质押资料。
func (b *OwnershipBook) RegisterPledgesFor(c *guanchao.Client, env guanchao.Environment) error {
	return guanchao.RegisterFor(c, PledgeEndpoint(), b.source, model.MethodCustom, b.pledges.scopes(), provider[OwnershipQuery, PledgePosition](b.Pledges), env)
}
