package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func addRicequant(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		add(Declaration{
			Path: Path{Source: "ricequant", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "security.reported_status_changes", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.105",
			Conditions: "本人已核 RQData HTTP 上市状态方法、沪深单券、历史身份、服务器及请求流量预算，仅限个人研究。变动日期和事由不可代替正式公告。不含留存、展示和分发。",
			Evidence:   "docs/sources/ricequant.md#ricequant",
		})
	}
}
