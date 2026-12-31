package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addQuantSonarIndex(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetIndex, Capability: "index.reported_bar", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.46",
			Conditions: "本人已获 FREE 指数日线及运行环境权限的非商业研究，仅按指定指数和交易日查询，按账户共享限额。转发、长期留存和对外展示另核",
			Evidence:   "docs/index-history.md#quantsonar",
		})
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetIndex, Capability: "index.reported_weights", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.41",
			Conditions: "仅本人已获 PRO 指数成分与权重产品及运行环境权限的非商业研究，按账户共享限额读取指定指数、交易日原报。转发、长期留存和对外展示另核",
			Evidence:   "docs/index-members.md#quantsonar",
		})
	}
}
