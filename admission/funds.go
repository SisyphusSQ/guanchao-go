package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func addFunds(add func(Declaration)) {
	for _, spec := range []struct{ capability, name string }{
		{"fund.reference", "基金基础信息"},
		{"fund.profile", "基金概况"},
	} {
		add(Declaration{
			Path: Path{Source: "lixinger", Market: model.MarketCN, Asset: model.AssetFund, Capability: spec.capability, Granularity: "snapshot", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.71",
			Conditions: "本人持有理杏仁开放平台" + spec.name + "产品及运行环境、额度和个人非商业研究授权，不代开通、共享或传播",
			Evidence:   "docs/fund-reference.md#lixinger",
		})
	}
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.reference", Granularity: "snapshot", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.71",
			Conditions: "本人已获 ETF 基础信息 basic、运行环境和额度许可，限个人非商业研究，不代开通、共享或传播",
			Evidence:   "docs/fund-reference.md#quantsonar",
		})
	}
}
