package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addConcepts(add func(Declaration)) {
	addPath := func(capability string, v model.Venue, asset model.AssetClass) {
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: v, Asset: asset, Capability: capability, Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.24",
			Evidence:   "docs/concepts.md#quantsonar",
			Conditions: "仅本人已获对应 PRO 板块或成员产品及运行环境权限的非商业研究，按账户共享额度取单日截面，不转发或建共享库",
		})
	}
	addPath("sector.concepts", "", "")
	for _, venue := range []model.Venue{"", model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		addPath("sector.concept_members", venue, model.AssetStock)
	}
}
