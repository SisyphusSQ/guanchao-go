package admission

import "github.com/SisyphusSQ/guanchao-go/model"

// 下列组合只描述审查对象，不宣称来源具备相应市场覆盖。
// 同组只共享拒绝理由，展开后每个市场、场所、能力和粒度均有独立的键。
type scope struct {
	market model.Market
	venues []model.Venue
	asset  model.AssetClass
}

type product struct {
	capability string
	grain      string
}

func addRestrictions(add func(Declaration)) {
	cn := func(asset model.AssetClass, venues ...model.Venue) scope {
		return scope{model.MarketCN, venues, asset}
	}
	sh, sz, bj := model.VenueXSHG, model.VenueXSHE, model.VenueBJSE
	stocks := cn(model.AssetStock, sh, sz, bj)
	shsz := cn(model.AssetStock, sh, sz)
	national := cn("", "")
	fund := cn("fund", "")
	index := cn(model.AssetIndex, "")
	global := scope{"GLOBAL", []model.Venue{""}, ""}
	deny := func(source string, area scope, mode Mode, role Role, status Status, reason string, products ...product) {
		for _, venue := range area.venues {
			for _, p := range products {
				d := Declaration{
					Path: Path{Source: source, Market: area.market, Venue: venue, Asset: area.asset, Capability: p.capability, Granularity: p.grain, Mode: mode},
					Role: role, Status: status, Reason: reason,
				}
				if source == "local" {
					d.Evidence = "docs/sources/admission.md#local"
				}
				add(d)
			}
		}
	}

	daily := product{"stock.daily", "day"}
	deny("longbridge", shsz, Online, Candidate, Pending, "仅限获权沪深 A 股。尚需核用户权益、量额单位和获准对照样本", daily)
	deny("tushare", shsz, Online, Candidate, Suspended, "第三方客户端许可及样本核对范围待核", daily)
	deny("mairui", shsz, Online, Candidate, Pending, "证书套餐与第三方集成许可待核", daily)
	deny("s16", shsz, Online, Candidate, Pending, "未核定独立 Go 协议实现与本地留存条件", daily)
	deny("s23", stocks, File, Primary, Pending, "须核用户合法来源、外部读档权、文件版本和量额单位", product{"file.tdx", "day"}, daily)
	deny("s23", stocks, Online, Primary, Suspended, "PC 软件导入依据不覆盖自动下载", daily)

	deny("s01", stocks, Online, Primary, Suspended, "网页行情的开放调用与非展示权未明", product{"stock.quote", "snapshot"}, product{"stock.snapshot", "snapshot"})
	deny("s01", shsz, Online, Primary, Suspended, "历史行情的使用范围待核", daily)
	// 待核表示对本次用户直连仍有实质疑点，暂停表示已有具体限制。用途确认不能改变任一结论。
	for _, venue := range shsz.venues {
		review := func(source string, p product, status Status, reason string) {
			add(Declaration{
				Path: Path{Source: source, Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: p.capability, Granularity: p.grain, Mode: Online},
				Role: Primary, Status: status, Reason: reason, ReviewedOn: directReview, Revision: "2026-12-30.5",
			})
		}
		trades := product{"stock.trades", "trade"}
		review("s01", trades, Suspended, "腾讯网站服务条款第 4.4、4.5 条限制未经授权的第三方软件取数，公开明细也缺来源序号和合并粒度")
		review("s04", trades, Pending, "东财成交明细的行情使用条件、记录身份和覆盖范围待核")
		review("s10", trades, Suspended, "新浪财经协议限制未经许可的程序获取，大单子集不能代表完整分笔")
		for _, grain := range []string{"1m", "5m", "15m", "30m", "60m"} {
			bars := product{"stock.bars", grain}
			review("s04", bars, Pending, "东财分钟行情的用户程序访问范围与行情复制限制适用性待核")
			review("s10", bars, Suspended, "新浪财经协议限制未经许可的程序获取，未核得分钟行情例外")
		}
	}
	deny("s02", stocks, Online, Primary, Suspended, "第三方软件接入受限，行情命令另有失效记录", product{"legacy.mootdx", "snapshot"}, daily, product{"stock.book", "snapshot"}, product{"stock.trades", "trade"})
	deny("s02", stocks, Online, Primary, Suspended, "未核得第三方工具与数据用途许可", product{"finance.snapshot", "quarter"}, product{"disclosure.hint", "event"})
	deny("s03", stocks, Online, Primary, Pending, "交易信息及席位统计使用范围待核", product{"flow.seats", "day"}, product{"flow.leaders", "day"}, product{"block.trades", "day"}, product{"margin.detail", "day"})
	deny("s03", stocks, Online, Primary, Pending, "公司披露与加工数据库权利待核", product{"equity.unlock", "event"}, product{"holder.count", "quarter"},
		product{"equity.distribution", "event"}, product{"security.halt", "event"}, product{"finance.guidance", "event"},
		product{"interaction.survey", "event"}, product{"equity.insiders", "event"}, product{"equity.buyback", "event"}, product{"security.ipo", "event"})
	deny("s03", shsz, Online, Primary, Pending, "周度质押资料需单核原始披露与加工权", product{"equity.pledge", "week"})
	deny("s03", cn("convertible", sh, sz), Online, Primary, Pending, "条款摘录和转债行情须分别核权", product{"convertible.terms", "event"})
	deny("s03", national, Online, Primary, Pending, "东财数据表与基准发布权须分审", product{"rate.lpr", "day"})
	deny("s04", stocks, Online, Primary, Suspended, "交易所行情与平台加工标签没有独立调用依据",
		product{"sector.members", "snapshot"}, product{"security.directory", "snapshot"}, product{"security.risk", "snapshot"}, product{"signal.heat", "snapshot"})
	deny("s04", national, Online, Primary, Suspended, "板块行情及统计口径使用权未明", product{"sector.rank", "snapshot"}, product{"sector.flow", "day"})
	deny("s04", stocks, Online, Primary, Suspended, "分档算法、历史使用条件和访问契约未明", product{"flow.security", "minute"}, product{"flow.security", "day"})
	deny("s05", national, Online, Primary, Pending, "须有研报检索专用开发规则与用户凭据条件", product{"research.nl", "report"})
	deny("s06", national, Online, Primary, Suspended, "研报索引与批量检索许可未明", product{"research.search", "report"})
	deny("s06", national, Online, Primary, Suspended, "原始附件的获取权与正文用途待核", product{"content.pdf", "document"})
	deny("s06", national, File, Primary, Pending, "自备原件需逐份核本地解析权", product{"content.pdf", "document"})
	deny("s07", stocks, Online, Primary, Suspended, "编辑内容与榜单产品许可未明", product{"signal.theme", "event"}, product{"signal.heat", "snapshot"})
	deny("s08", national, Online, Primary, Suspended, "互联互通分渠道的正式披露与调用权限未明", product{"flow.connect", "minute"})
	deny("local", national, File, Primary, Pending, "自有历史记录须有日期及原发布者使用依据", product{"flow.connect", "day"})
	deny("s09", stocks, Online, Primary, Pending, "原始行情和供应商均线的程序化访问待核", daily, product{"indicator.trend", "day"})
	deny("s10", stocks, Online, Primary, Suspended, "财报与加工数据未明确授权", product{"finance.statements", "quarter"}, product{"stock.factor", "day"})
	deny("s10", national, Online, Primary, Suspended, "研报目录批量查询权未核", product{"research.search", "report"})
	deny("s10", cn("option", sh, sz), Online, Primary, Suspended, "ETF 期权行情与衍生指标权限未核", product{"option.chain", "snapshot"}, product{"option.quotes", "snapshot"}, product{"option.greeks", "snapshot"})
	deny("s10", cn("future", ""), Online, Primary, Suspended, "逐场所核期货行情和连续序列权限", product{"future.quote", "snapshot"}, product{"future.history", "day"})
	deny("s10", scope{"GLOBAL", []model.Venue{""}, "future"}, Online, Primary, Suspended, "A50 境外行情和指数使用范围待核", product{"future.quote", "snapshot"})
	deny("s11", stocks, Online, Primary, Suspended, "一致预期产品与原报告许可均未明", product{"research.consensus", "snapshot"})
	deny("s12", global, Online, Primary, Suspended, "快讯流需独立许可", product{"news.flash", "event"})
	deny("s13", stocks, Online, Primary, Pending, "公告批量读取及版本留存许可待核", product{"disclosure.notice", "event"})
	deny("s13", cn(model.AssetStock, sz), Online, Primary, Suspended, "互动问答文字使用范围未核", product{"interaction.qa", "event"})

	for _, exchange := range []struct {
		source string
		venue  model.Venue
	}{{"s14", sh}, {"s15", sz}} {
		deny(exchange.source, cn(model.AssetETF, exchange.venue), File, Primary, Pending, "须核对 ETF 份额统计文件的使用范围", product{"etf.shares", "day"})
		deny(exchange.source, cn(model.AssetStock, exchange.venue), File, Backup, Pending, "交易信息的文件使用权待核", product{"flow.seats", "day"}, product{"margin.detail", "day"})
	}
	deny("s16", shsz, Online, Primary, Pending, "Go 直连与历史存档范围未明", product{"finance.valuation", "day"}, product{"security.listing", "event"}, product{"security.risk", "snapshot"})
	deny("s17", stocks, File, Primary, Pending, "分类版本与外部工具解析权待核", product{"sector.history", "event"})
	deny("s18", national, File, Primary, Pending, "需社融文件的专用下载和提取条件", product{"macro.credit", "month"})
	deny("s19", national, Online, Primary, Pending, "人工下载条件不覆盖数据库自动查询", product{"macro.pmi", "month"}, product{"macro.series", "month"})
	deny("s19", national, File, Primary, Pending, "通用序列需按具体发布者分别核权", product{"macro.series", "month"}, product{"macro.money", "month"})
	for _, source := range []string{"s20", "s21"} {
		deny(source, index, File, Primary, Pending, "指数行情、成分及权重文件的外部使用范围待核",
			product{"index.members", "snapshot"}, product{"index.weights", "snapshot"}, product{"index.daily", "day"})
	}
	deny("s20", index, File, Primary, Pending, "估值指标使用范围和历史权限待核", product{"index.valuation", "snapshot"})
	deny("s24", global, Online, Primary, Suspended, "快讯及全球经济日历的开发接入依据未明", product{"news.flash", "event"}, product{"macro.calendar", "event"})
	deny("s25", national, Online, Primary, Suspended, "需节目目录及链接许可", product{"news.program", "day"})
	deny("s26", cn(model.AssetStock, sh), Online, Primary, Suspended, "互动平台的程序化使用许可未明", product{"interaction.qa", "event"})
	deny("s27", cn("bond", ""), Online, Primary, Pending, "曲线产品与历史导出权待核", product{"bond.curve", "day"})
	deny("s28", national, Online, Primary, Suspended, "基准品种及自动获取许可须分别核实", product{"rate.repo", "day"}, product{"rate.shibor", "day"}, product{"fx.fixing", "day"})
	for _, exchange := range []struct {
		source string
		venue  model.Venue
	}{
		{"s29", "SHFE"}, {"s30", "INE"}, {"s31", "CZCE"}, {"s32", "CFFEX"}, {"s33", "GFEX"},
	} {
		venue := exchange.venue
		deny(exchange.source, cn("future", venue), File, Primary, Pending, "期货交易资料的盘后使用条件待核", product{"future.daily", "day"})
		deny(exchange.source, cn("option", venue), File, Primary, Pending, "期权结算文件的使用条件待核", product{"option.daily", "day"})
		if exchange.source != "s33" {
			deny(exchange.source, cn("future", venue), File, Primary, Pending, "会员排名和留存范围待核", product{"future.members", "day"})
		}
	}
	deny("s34", cn("metal", "SGE"), Online, Primary, Suspended, "现货和延期合约使用许可待核", product{"metal.daily", "day"})
	deny("s35", stocks, Online, Primary, Suspended, "缺分市场历史行情程序化使用依据", daily)
	deny("s36", fund, Online, Primary, Pending, "须逐产品确认基金资料与加工结果的使用权",
		product{"fund.directory", "snapshot"}, product{"fund.nav", "day"}, product{"fund.holdings", "quarter"}, product{"fund.rank", "snapshot"})

	deny("x-search", stocks, Online, Primary, Pending, "个股新闻索引需单独核权", product{"news.stock", "event"})
	deny("x-news", global, Online, Primary, Pending, "全球资讯接口需单独核权", product{"news.flash", "event"})
	deny("x-pools", stocks, Online, Primary, Pending, "涨跌停池需单独核行情加工权限",
		product{"limit.up", "day"}, product{"limit.break", "day"}, product{"limit.down", "day"}, product{"limit.next", "day"})
	deny("x-watch", stocks, Online, Primary, Pending, "重点监控名单访问范围待核", product{"signal.watch", "event"})
	deny("x-moves", stocks, Online, Primary, Pending, "异动明细与汇总的访问条件待核", product{"signal.moves", "event"}, product{"signal.count", "day"})
	deny("x-heat", stocks, Online, Primary, Pending, "热度算法与标签使用权待核", product{"signal.heat", "snapshot"}, product{"signal.concepts", "snapshot"})

	// 备用路径同样需要逐条准入。它们不会因主源失败而自动启用。
	deny("s10", stocks, Online, Backup, Suspended, "日级加工指标未获准", product{"flow.security", "day"})
	deny("s15", cn(model.AssetStock, sz), Online, Backup, Pending, "公告索引程序化使用权待核", product{"disclosure.notice", "event"})
	deny("x-notice", cn(model.AssetStock, sh), Online, Backup, Pending, "沪市公告的独立接口待核", product{"disclosure.notice", "event"})
	deny("s22", cn(model.AssetStock, bj), Online, Backup, Suspended, "北交所行情使用方式与地域许可未核", product{"stock.quote", "snapshot"})
	deny("s01", stocks, Online, Backup, Suspended, "分档资金流使用范围未明", product{"flow.security", "day"})
	deny("s01", national, Online, Backup, Suspended, "板块排行授权待核", product{"sector.rank", "snapshot"})
	deny("s01", stocks, Online, Backup, Suspended, "板块归属授权待核", product{"sector.members", "snapshot"})
	deny("s12", stocks, Online, Backup, Suspended, "涨停池及人工归因须单独授权", product{"limit.up", "day"})
	deny("s37", stocks, Online, Backup, Suspended, "第三方工具与明细数据使用受限", product{"block.trades", "day"}, product{"flow.seats", "day"})
	deny("s14", shsz, Online, Backup, Suspended, "沪深日线及非展示权未获准", daily)
}
