package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addSparkHalts(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "sparkdata", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "security.reported_halts", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.104",
			Conditions: "本人已核基础行情停复牌记录、当期股票身份、目标环境和租户预算。单券单页个人研究，限当前任务短暂使用，不落盘、不对外提供",
			Evidence:   "docs/sources/spark-halts.md#sparkdata",
		})
	}
}
