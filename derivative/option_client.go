package derivative

import (
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	optionContractEndpoint = guanchao.NewEndpoint[OptionQuery, OptionLeg]("option.contract", OptionQuery.describe)
	optionChainEndpoint    = guanchao.NewEndpoint[OptionChainQuery, OptionRow]("option.chain", OptionChainQuery.describe)
	optionSummaryEndpoint  = guanchao.NewEndpoint[OptionSummaryQuery, OptionSummary]("option.summary", OptionSummaryQuery.describe)
)

// OptionContractEndpoint 按具体合约返回报价及日表。
func OptionContractEndpoint() *guanchao.Endpoint[OptionQuery, OptionLeg] {
	ep := *optionContractEndpoint
	return &ep
}

// OptionChainEndpoint 按标的、实际到期月份及调整系列查询 T 型报价。
func OptionChainEndpoint() *guanchao.Endpoint[OptionChainQuery, OptionRow] {
	ep := *optionChainEndpoint
	return &ep
}

// OptionSummaryEndpoint 仅返回系列级统计。
func OptionSummaryEndpoint() *guanchao.Endpoint[OptionSummaryQuery, OptionSummary] {
	ep := *optionSummaryEndpoint
	return &ep
}

func (b *Options) scopes(summary bool) []guanchao.Scope {
	var scopes []guanchao.Scope
	seen := make(map[model.Venue]bool)
	add := func(venue model.Venue, grain string) {
		if !seen[venue] {
			scopes = append(scopes, optionScope(venue, grain, ""))
			seen[venue] = true
		}
	}
	if summary {
		for _, rows := range b.summaries {
			for _, s := range rows {
				add(s.Series.Venue, "day")
			}
		}
	} else {
		for _, rows := range b.catalog.rules {
			for _, row := range rows {
				if row.Option != nil {
					add(row.ID.Venue, "snapshot")
					break
				}
			}
		}
	}
	return scopes
}

// RegisterContracts 注册目录中具备期权专属规格的场所。合约清单用 Catalog.RegisterContracts。
func (b *Options) RegisterContracts(c *guanchao.Client) error {
	return guanchao.Register(c, OptionContractEndpoint(), b.source, model.MethodCustom, b.scopes(false), localReader[OptionQuery, OptionLeg](b.Contract))
}

// RegisterChains 注册自有 T 型报价端点。
func (b *Options) RegisterChains(c *guanchao.Client) error {
	return guanchao.Register(c, OptionChainEndpoint(), b.source, model.MethodCustom, b.scopes(false), localReader[OptionChainQuery, OptionRow](b.Chain))
}

// RegisterSummaries 仅为提供了系列统计的场所注册汇总查询。
func (b *Options) RegisterSummaries(c *guanchao.Client) error {
	return guanchao.Register(c, OptionSummaryEndpoint(), b.source, model.MethodCustom, b.scopes(true), localReader[OptionSummaryQuery, OptionSummary](b.Summary))
}
