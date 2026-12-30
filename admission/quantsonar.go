package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func addQuantSonar(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "equity.dividends", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.18",
			Conditions: "本人已获 PRO 或以上对应分红产品及运行环境权限，只做个人非商业研究，按单只股票查询，不试用、转售、转发或建共享库",
			Evidence:   "docs/sources/quantsonar.md#quantsonar",
		})
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "finance.disclosure_dates", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.27",
			Conditions: "本人已获 PRO 或以上财报披露日历及运行环境权限，只做个人非商业研究，按单只股票查询，不试用、转售、转发或建共享库",
			Evidence:   "docs/sources/quantsonar.md#quantsonar",
		})
	}
}
