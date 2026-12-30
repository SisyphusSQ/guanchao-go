package admission

import "github.com/SisyphusSQ/guanchao-go/model"

// 公告、新闻和研报的目录与正文权限逐产品声明，不能从匿名行情继承。
func addInformation(add func(Declaration)) {
	add(Declaration{
		Path: Path{Source: "meoz", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_day", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.50",
		Conditions: "仅本人已核实历史公告产品与当前设备或后台权限的账户，逐日查留存目录，另核共享和单产品额度。不含正文、附件、存档与展示权",
		Evidence:   "docs/sources/meoz-information.md#meoz",
	})
	add(Declaration{
		Path: Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "news.reported_stocks", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.55",
		Conditions: "仅本人已获个股资讯列表及当前设备或服务器权限的账户，沪深 A 股逐只查询，按账户共享预算。不含新闻原文、转载、对外展示及存档",
		Evidence:   "docs/sources/ashare-information.md#ashareapi",
	})
	add(Declaration{
		Path: Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_stock", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.51",
		Conditions: "仅本人已获公告列表及当前设备或后台权限的账户，沪深 A 股按单券和明确页数预算查询。不含正文、原件、附件、存档和展示",
		Evidence:   "docs/sources/ashare-information.md#ashareapi",
	})
	add(Declaration{
		Path: Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_detail", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.52",
		Conditions: "仅本人已获公告详情和当前设备或服务器阅读权限的账户，按已核单券公告编号逐篇取文本或链接存在证据。不下载外站 PDF，不含转载、存档与展示",
		Evidence:   "docs/sources/ashare-information.md#ashareapi",
	})
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		add(Declaration{
			Path: Path{Source: "meoz", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: "interaction.reported_qa", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.57",
			Conditions: "仅本人已确认沪深历史互动问答、当前设备或后台权限、账户共享预算和单产品额度时查询。仅限个人研究，正文读取另核。不含留存、转载与展示",
			Evidence:   "docs/sources/meoz-information.md#meoz",
		})
	}
}
