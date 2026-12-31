package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addRicequant(add func(Declaration)) {
	add(Declaration{
		Path: Path{Source: "ricequant", Market: model.MarketCN, Capability: "fx.reported_cny_fixing", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.124",
		Conditions: "本人已核 RQData HTTP 即期中间价、基准数据使用权、单币对历史、个人服务器和流量预算，仅限个人研究。不含远期、长期留存、对外展示或分发。",
		Evidence:   "docs/sources/rq-fixing.md#ricequant",
	})
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		add(Declaration{
			Path: Path{Source: "ricequant", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "security.reported_status_changes", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.105",
			Conditions: "本人已核 RQData HTTP 上市状态方法、沪深单券、历史身份、服务器及请求流量预算，仅限个人研究。变动日期和事由不可代替正式公告。不含留存、展示和分发。",
			Evidence:   "docs/sources/ricequant.md#ricequant",
		})
		add(Declaration{
			Path: Path{Source: "ricequant", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "security.reported_warning_changes", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.106",
			Conditions: "本人已核 RQData HTTP 特别处理方法、沪深单券全期、服务器和流量，仅限个人研究。正式实施、转换及撤销范围另核。不含留存、展示或分发。",
			Evidence:   "docs/sources/ricequant.md#ricequant",
		})
	}
}
