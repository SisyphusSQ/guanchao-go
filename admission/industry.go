package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addIndustries(add func(Declaration)) {
	for _, v := range []model.Venue{"", model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: "sector.industries", Granularity: "snapshot", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.23",
			Evidence:   "docs/industry.md#quantsonar",
			Conditions: "限本人已获股票行业产品与运行环境权限的非商业研究，遵守账户共享额度，不转发、不建共享库，当前所属不作历史依据",
		})
	}
}
