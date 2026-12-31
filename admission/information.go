package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

// 公告、新闻和研报的目录与正文权限逐产品声明，不能从匿名行情继承。
func addInformation(add func(Declaration)) {
	addSFC(add)
	add(Declaration{
		Path: Path{Source: "fed-rss", Market: "US", Capability: "news.fed_press", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.140",
		Conditions: "本人非商业低频订阅美联储理事会 All Press Releases 公开索引，保留理事会署名。仅当前窗口，不取摘要、正文或第三方资料",
		Evidence:   "docs/sources/fed.md#fed-rss",
	})
	add(Declaration{
		Path: Path{Source: "hscloud", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_market_originals", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.129",
		Conditions: "限本人核实实名订购、第三方授权、后台环境、预算和响应契约后，单独批准 896 沪深跨场所公告目录。显式单页，证券归属另核，不保证增量、版次或完整，不含原件、存档及展示权",
		Evidence:   "docs/sources/hscloud.md#hscloud",
	})
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		for _, spec := range []struct{ capability, grain, revision, conditions string }{
			{"disclosure.reported_originals", "day", "2026-12-31.125", "896 单券公告原文目录，按公告日期条件逐页查，未证完整或版本。不含正文、附件"},
			{"disclosure.reported_text", "event", "2026-12-31.126", "896 单件公告文字，逐件核对编号、版次和分件，不含附件"},
			{"disclosure.reported_location", "event", "2026-12-31.127", "896 单件文件目标，按表名和编号取元数据，单独核准文件站、版次与有效期。不含下载"},
		} {
			add(Declaration{
				Path: Path{Source: "hscloud", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: spec.capability, Granularity: spec.grain, Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: spec.revision,
				Conditions: "限本人另核实名订购、第三方授权、后台环境、账户频率和流量及实际响应契约后使用。" + spec.conditions + "、存档或展示权",
				Evidence:   "docs/sources/hscloud.md#hscloud",
			})
		}
	}
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: "research.reported_analyst", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.60",
			Conditions: "本人确认 PRO 券商报告、标的有效身份、人民币计量和服务器环境，按账户预算取研报日期间原报。预测期和公开时间另核，不含存档、转载及展示权",
			Evidence:   "docs/forecasts.md#quantsonar",
		})
		if v != model.VenueBJSE {
			add(Declaration{
				Path: Path{Source: "ashareapi", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: "research.reported_consensus", Granularity: "snapshot", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.60",
				Conditions: "仅本人已核专业档一致预期、账户预算及本人服务器环境后取沪深单券截面。单位、窗口和样本另核，不含存档、转载及展示权",
				Evidence:   "docs/forecasts.md#ashareapi",
			})
		}
	}
	for _, item := range []struct{ task, grain string }{{"research.minerals_annual", "year"}, {"research.minerals_document", "pdf"}} {
		add(Declaration{
			Path: Path{Source: "usgs-mcs", Market: "GLOBAL", Capability: item.task, Granularity: item.grain, Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.89",
			Conditions: "仅 USGS 官方 Mineral Commodity Summaries 系列单年目录，与本人另行核权的同站当期 PDF。仅限个人研究，署名，不复用第三方材料，不转发",
			Evidence:   "docs/sources/usgs.md#usgs-mcs",
		})
	}
	for _, capability := range []string{"research.reported_list", "research.reported_text"} {
		for _, asset := range []model.AssetClass{model.AssetStock, ""} {
			add(Declaration{
				Path: Path{Source: "ashareapi", Market: model.MarketCN, Asset: asset, Capability: capability, Granularity: "event", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.59",
				Conditions: "仅已核专业研报产品、本人后台环境及共享预算的账户。沪深 A 股或本人已核所属行业的 pt 板块。目录和逐篇文字独立确认，不含 PDF、存档、展示或转载权",
				Evidence:   "docs/sources/ashare-information.md#ashareapi",
			})
		}
	}
	add(Declaration{
		Path: Path{Source: "meoz", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_day", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.50",
		Conditions: "仅本人已核实历史公告产品与当前设备或后台权限的账户，逐日查留存目录，另核共享和单产品额度。不含正文、附件、存档与展示权",
		Evidence:   "docs/sources/meoz-information.md#meoz",
	})
	add(Declaration{
		Path: Path{Source: "ashareapi", Market: "GLOBAL", Capability: "news.reported_flash", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.110",
		Conditions: "仅限已核标准及以上档快讯、本人后台环境、预算及第三方内容处理权的个人研究。只交付索引，不授予存档、正文、转发或展示权",
		Evidence:   "docs/sources/ashare-flash.md#ashareapi",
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
		for _, capability := range []string{"interaction.reported_surveys", "interaction.reported_participants"} {
			add(Declaration{
				Path: Path{Source: "asharehub", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: capability, Granularity: "day", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.58",
				Conditions: "限本人确认所选调研产品、当前设备或服务器权限及共享额度后按接待日查询。阅读正文另核，不含展示、存档或转发。原报无法证明公开时点和跨页版本",
				Evidence:   "docs/sources/asharehub.md#asharehub",
			})
		}
		add(Declaration{
			Path: Path{Source: "meoz", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: "interaction.reported_qa", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.57",
			Conditions: "仅本人已确认沪深历史互动问答、当前设备或后台权限、账户共享预算和单产品额度时查询。仅限个人研究，正文读取另核。不含留存、转载与展示",
			Evidence:   "docs/sources/meoz-information.md#meoz",
		})
	}
}
