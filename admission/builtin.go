package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

const (
	initialRevision = "2026-12-29.2"
	reviewedOn      = "2026-12-29"
	directRevision  = "2026-12-30.4"
	directReview    = "2026-12-30"
	accessPage      = "docs/sources/access.md#"
)

var builtin = Catalog{entries: buildEntries()}

func buildEntries() map[Path]Declaration {
	entries := make(map[Path]Declaration)
	for _, d := range declarations() {
		entries[d.Path] = d
	}
	return entries
}

// 仅在这里逐条纳入有依据的路径。交易日历是场所资料，没有资产类别。
func declarations() []Declaration {
	var entries []Declaration
	add := func(d Declaration) {
		if d.ReviewedOn == "" {
			d.ReviewedOn = reviewedOn
		}
		if d.Revision == "" {
			d.Revision = initialRevision
		}
		if d.Evidence == "" {
			d.Evidence = accessPage + d.Source
		}
		entries = append(entries, d)
	}
	addMacro(add)
	addInformation(add)
	addDisclosedTrading(add)
	addStockReports(add)
	addSparkHalts(add)
	addRicequant(add)
	addLixinger(add)
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE, ""} {
		entry := Declaration{
			Path: Path{Source: "sparkdata", Market: model.MarketCN, Venue: v, Capability: "margin.reported_market", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.85",
			Conditions: "本人已获资金与交易模块的两融市场统计、所查市场及目标环境权益，按已核市场字典和账户窗口自用，禁止对外展示或转发",
			Evidence:   "docs/sources/sparkdata.md#sparkdata",
		}
		add(entry)
		if v != "" {
			entry.Capability, entry.Asset = "margin.reported_detail", model.AssetStock
			entry.Conditions = "本人已获资金与交易模块的个股两融、所查股票及目标环境权益，按账户窗口自用，禁止对外展示或转发"
			add(entry)
		}
	}
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "sparkdata", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "equity.reported_issuances", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.90",
			Conditions: "本人已获财务与基本面增发产品、目标环境和所查证券使用权，按租户窗口单股单页查询，仅供个人研究，不对外展示或转发",
			Evidence:   "docs/sources/sparkdata.md#sparkdata",
		})
	}
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		add(Declaration{
			Path: Path{Source: "moomoo", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "equity.reported_buybacks", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.50",
			Conditions: "本人已获所在地区、运行环境、行情读取与股票回购历史权限，按账户与 IP 共同限制，仅个人研究，不共享或转发",
			Evidence:   "docs/sources/moomoo.md#moomoo",
		})
	}
	addFunds(add)
	addQuantSonar(add)
	addReportedQuotes(add)
	addIntraday(add)
	addBeijingBars(add)
	addSH2(add)
	addTradeCalendar(add)
	addIndustries(add)
	addConcepts(add)
	addSectorPrices(add)
	for _, c := range []struct {
		source   string
		venue    model.Venue
		material string
	}{
		{"s14", model.VenueXSHG, "沪市原发普通休市通知"},
		{"s15", model.VenueXSHE, "深市原发普通交易日历、休市安排或独立核清的全市场月交易日数，限日历核对"},
	} {
		path := Path{Source: c.source, Market: model.MarketCN, Venue: c.venue, Capability: "calendar.sessions", Granularity: "day", Mode: File}
		add(Declaration{Path: path, Role: Primary, Status: Approved, RequiredUse: PersonalCalendar,
			Conditions: "个人非商业自用，限合法手动取得、无额外限制的" + c.material})
		path.Mode = Online
		add(Declaration{Path: path, Role: Primary, Status: Pending, Reason: "未核得日历自动下载依据"})
		basket := Path{Source: c.source, Market: model.MarketCN, Venue: c.venue, Asset: model.AssetETF, Capability: "etf.basket", Granularity: "day", Mode: File}
		add(Declaration{
			Path: basket,
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-30", Revision: "2026-12-30.3",
			Conditions: "仅限本人手动取得且有权用于个人非商业研究的交易所公开 ETF 申购赎回清单 XML，本机核对，不自动下载或转发",
		})
		// 单份基金公告与交易所行情、公告索引分开审查，也可独立暂停。
		basket.Mode = Online
		add(Declaration{
			Path: basket,
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: directRevision,
			Conditions: "仅限本人有权用于非商业研究的单份 ETF 申购赎回清单 XML，按指定代码和业务日直连交易所公开下载入口，本机核对，不批量采集、转发或建库",
		})
	}
	add(Declaration{
		Path: Path{Source: "efunds100", Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetETF, Capability: "etf.basket", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.6",
		Conditions: "限本人有权用于非商业研究的易方达深证 100 场内申赎清单单份公开文本，按管理人提供的明确链接本机核对，不枚举、转发或建库",
	})
	add(Declaration{
		Path: Path{Source: "nbs-rss", Market: model.MarketCN, Capability: "macro.releases", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.9",
		Conditions: "仅本人低频订阅国家统计局数据发布 RSS 自行发布的统计资料，保留来源和解释，不抓网页、转载、建库或转发",
		Evidence:   "docs/sources/nbs-rss.md#nbs-rss",
	})
	add(Declaration{
		Path: Path{Source: "s19", Market: model.MarketCN, Capability: "macro.pmi", Granularity: "month", Mode: File},
		Role: Primary, Status: Approved, RequiredUse: PublishedStatistics,
		Conditions: "仅限按栏目条件手动取得的国家统计局自行发布的 PMI 资料，本地分析并保留来源和指标解释",
	})
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		add(Declaration{
			Path: Path{Source: "ddbsample", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.trade_details", Granularity: "trade_detail", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.7",
			Conditions: "限本人有权开展的非商业学习，单次读取 DolphinDB 公开教材 2013-01-04 指定一只沪深人民币 A 股的原报明细，不批量、建库或转发",
		})
	}
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "ashareminute", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.bars", Granularity: "1m", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: directRevision,
			Conditions: "仅限本人有权用于非商业研究的公开历史快照，按已核版本和摘要直读一只股票的未复权分钟文件，不批量采集、转发或建库",
		})
		add(Declaration{
			Path: Path{Source: "local", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "indicator.trend", Granularity: "day", Mode: Compute},
			Role: Primary, Status: Approved, RequiredUse: OwnInputs,
			Conditions: "只对用户有权使用的日线输入做本地计算，不获取或分发原始数据",
			Evidence:   "docs/sources/admission.md#local",
		})
	}
	add(Declaration{
		Path: Path{Source: "moneytree", Market: model.MarketCN, Asset: model.AssetStock, Capability: "stock.daily_reference", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.143",
		Evidence:   "docs/market-breadth.md#moneytree",
		Conditions: "本人设备或个人服务器按共享匿名额度核对指定日、已确认人民币 A 股的收盘价、涨跌参考价及手数。北市限切换后的 920 代码，仅限非商业研究，不扫库或转发",
	})
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "moneytree", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.daily", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.19",
			Evidence:   "docs/historical-daily.md#moneytree",
			Conditions: "限本人控制的设备按匿名额度取已核人民币 A 股未复权日线，供本机或个人服务器非商业研究，不扫库或转发。北市普通入口限切换后的 920，历史入口只按逐券核实的身份有效期取个股文件或指定日期截面",
		})
		add(Declaration{
			Path: Path{Source: "moneytree", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.factor_snapshot", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.44",
			Evidence:   "docs/adjustments.md#moneytree",
			Conditions: "仅限本人非商业研究，在本人设备或服务器按匿名额度取已核人民币股票的个股累计因子快照，北市仅限 2025-10-09 起已核实的 920 代码。不得遍历全库或转发",
		})
	}
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		add(Declaration{
			Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.daily", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.10",
			Evidence:   "docs/daily-batch.md#tickflow",
			Conditions: "限本人本机或个人服务器非商业研究，直连匿名接口查询 2024 年以来已结束的沪深人民币 A 股未复权日线，不对外提供行情",
		})
		for _, grain := range []string{"week", "month"} {
			add(Declaration{
				Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.bars", Granularity: grain, Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.16",
				Evidence:   "docs/stock-periods.md#tickflow",
				Conditions: "限本人本机或个人服务器非商业研究，直连免费接口查询沪深人民币 A 股 2024 年起已结束的未复权完整自然周月线，禁止对外提供行情",
			})
		}
	}
	add(Declaration{
		Path: Path{Source: "sh1", Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Capability: "stock.daily", Granularity: "day", Mode: File},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-30", Revision: "2026-12-30.1",
		Conditions: "限本人合法取得且有权本地核对的沪市主板 A 股 SH1 Day 文件，个人非商业学习研究，不自动下载或转发",
	})
	for _, source := range []string{"moneytree", "tickflow"} {
		declaration := Declaration{
			Path:   Path{Source: source, Market: model.MarketCN, Asset: model.AssetStock, Capability: "security.stock_list", Granularity: "snapshot", Mode: Online},
			Status: Approved, Role: Primary, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.8",
			Evidence:   "docs/stock-directory.md#" + source,
			Conditions: "本人有权用于非商业研究的沪深北股票目录，按共享出口限额在本人控制的设备或服务器匿名获取，禁止对外提供原始名录服务",
		}
		add(declaration)
		if source == "tickflow" {
			declaration.Capability = "security.stock_detail"
			declaration.Conditions = "本人有权用于非商业研究的单只股票资料，按共享出口限额在本人控制的设备或服务器匿名获取，不转发"
			for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
				declaration.Venue = venue
				add(declaration)
			}
		}
	}
	for _, capability := range []string{"security.stock_pools", "security.stock_pool_members"} {
		add(Declaration{
			Path: Path{Source: "tickflow", Market: model.MarketCN, Asset: model.AssetStock, Capability: capability, Granularity: "snapshot", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.141",
			Conditions: "个人非商业研究，按共享出口预算在本人设备或服务器匿名查询沪深北 A 股、沪深退市及申万行业池，仅限采集时所报，不对外提供",
			Evidence:   "docs/stock-directory.md#tickflow",
		})
	}
	addQuantSonarIndex(add)
	addIndex(add)
	addSubscription(add)
	addRestrictions(add)
	return entries
}
