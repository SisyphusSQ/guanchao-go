package equity

import (
	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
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

// RegisterBuybacks 注册自有回购披露的本地查询。
func (b *OwnershipBook) RegisterBuybacks(c *guanchao.Client) error {
	return guanchao.Register(c, BuybackEndpoint(), b.source, model.MethodCustom, b.buybacks.scopes(), provider[OwnershipQuery, BuybackProgress](b.Buybacks))
}

// RegisterHoldings 注册自有股东增减持披露的本地查询。
func (b *OwnershipBook) RegisterHoldings(c *guanchao.Client) error {
	return guanchao.Register(c, HoldingEndpoint(), b.source, model.MethodCustom, b.holdings.scopes(), provider[OwnershipQuery, HoldingChange](b.Holdings))
}

// RegisterPledges 注册自有质押事件和存量的本地查询。
func (b *OwnershipBook) RegisterPledges(c *guanchao.Client) error {
	return guanchao.Register(c, PledgeEndpoint(), b.source, model.MethodCustom, b.pledges.scopes(), provider[OwnershipQuery, PledgePosition](b.Pledges))
}
