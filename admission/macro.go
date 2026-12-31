package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

// 宏观统计按发布者、市场和频率逐项登记。不同机构的参考值和定盘价不共享准入。
func addMacro(add func(Declaration)) {
	for _, spec := range []struct{ capability, revision, reason string }{
		{"macro.m1_yoy", "2026-12-31.131", "M1 同比首次匿名请求 HTTP 403"},
		{"macro.m2_balance", "2026-12-31.132", "M2 余额未发请求"},
		{"macro.tsf_stock", "2026-12-31.133", "社融存量未发请求"},
		{"macro.tsf_flow", "2026-12-31.134", "社融月增量未发请求"},
		{"macro.new_rmb_loans", "2026-12-31.135", "新增人民币贷款未发请求"},
	} {
		add(Declaration{
			Path: Path{Source: "chinadata", Market: model.MarketCN, Capability: spec.capability, Granularity: "month", Mode: Online},
			Role: Candidate, Status: Suspended, ReviewedOn: "2026-12-31", Revision: spec.revision,
			Reason:   spec.reason + "。因同一服务拒绝 M1 请求，全组暂停，待核实访问条件和实际协议",
			Evidence: "docs/sources/chinadata.md#chinadata",
		})
	}
	add(Declaration{
		Path: Path{Source: "taifex", Market: "TW", Venue: "TAIFEX", Asset: model.AssetFuture, Capability: "commodity.daily_report", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.128",
		Conditions: "限本人已确认网站使用条款和政府资料开放授权、保留署名，按公开资料集 11319 低频只读 GDF 和 BRF 指定交割月和时段。无网站抓取、主力推断、转发或代开通",
		Evidence:   "docs/sources/taifex.md#taifex",
	})
	for _, spec := range []struct{ capability, revision, product string }{
		{"commodity.contract", "2026-12-31.122", "合约资料"},
		{"commodity.session", "2026-12-31.123", "单场次原报"},
	} {
		for _, venue := range []string{"XCEC", "XNYM"} {
			add(Declaration{
				Path: Path{Source: "massive", Market: "US", Venue: model.Venue(venue), Asset: model.AssetFuture, Capability: spec.capability, Granularity: "day", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: spec.revision,
				Conditions: "仅本人已核准 Massive " + spec.product + "实际档位、市场、环境、额度与留存且 CME 直接许可覆盖非展示自用研究。限定 GC、HG、CL 具体合约，不代理开通、不转发、不代算结算价",
				Evidence:   "docs/sources/massive.md#massive",
			})
		}
	}
	add(Declaration{
		Path: Path{Source: "bea", Market: "US", Capability: "macro.release_schedule", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.121",
		Conditions: "本人低频订阅美国经济分析局公开 ICS，保留出处及原时区，只读本局发布计划，不替代实际统计或其他账户产品，不转载正文",
		Evidence:   "docs/sources/bea.md#bea",
	})
	add(Declaration{
		Path: Path{Source: "cnb", Market: "CZ", Capability: "fx.reference", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.139",
		Conditions: "仅限本人低频按公布日读取一份捷克国家银行参考汇率 TXT，保留 Source: the CNB，单列派生结果，不修改或分发原表",
		Evidence:   "docs/sources/cnb.md#cnb",
	})
	add(Declaration{
		Path: Path{Source: "ecb", Market: "EA", Capability: "fx.reference", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.11",
		Conditions: "仅本人低频读取 ECB 自行发布的欧元参考价 XML，注明 ECB 来源，原始统计和元数据保持不变，另列用户换算，限信息用途",
		Evidence:   "docs/sources/ecb.md#ecb",
	})
	for _, capability := range []string{"rate.treasury_par", "rate.treasury_real_par"} {
		add(Declaration{
			Path: Path{Source: "treasury", Market: "US", Capability: capability, Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.13",
			Conditions: "仅本人按发布节奏低频读取美国财政部月度利率 XML，分开使用名义及 TIPS 实际平价曲线，保留出处、原始期限和单位，不建库或转发",
			Evidence:   "docs/sources/treasury.md#treasury",
		})
	}
	add(Declaration{
		Path: Path{Source: "nbs-nsdp", Market: model.MarketCN, Capability: "macro.nsdp", Granularity: "snapshot", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.136",
		Conditions: "仅本人非商业研究，低频读取国家统计局自行发布的国家主要数据表当前两期指定指标，保留网站署名。不读取外链、数据库或转载内容，不建库或转发",
		Evidence:   "docs/sources/nsdp.md#nbs-nsdp",
	})
	add(Declaration{
		Path: Path{Source: "nbs-rss", Market: "CN", Capability: "macro.indicators", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.14",
		Conditions: "仅本人低频订阅国家统计局数据发布 RSS 中明确报告的全国指标，限个人非商业研究，保留来源和解释，不抓网页、转载、建库或转发",
		Evidence:   "docs/sources/nbs-rss.md#nbs-rss",
	})
	add(Declaration{
		Path: Path{Source: "nbs-rss", Market: "CN", Capability: "macro.credit_annual", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.15",
		Conditions: "仅本人低频读取国家统计局数据发布 RSS 全国年度统计公报内的金融统计，限个人非商业研究，注明国家统计局发布和人民银行供数，保留口径，不抓网页、转载、建库或转发",
		Evidence:   "docs/sources/nbs-credit.md#nbs-rss",
	})
	add(Declaration{
		Path: Path{Source: "nbs-rss", Market: "CN", Capability: "news.statistical_releases", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.54",
		Conditions: "仅本人低频订阅国家统计局数据发布 RSS 自有栏目索引，保留归属和原文链接，限个人非商业研究，不读链接、不返回正文或摘要、不转载或建库",
		Evidence:   "docs/sources/nbs-rss.md#nbs-rss",
	})
	add(Declaration{
		Path: Path{Source: "nbp", Market: "PL", Capability: "commodity.gold_reference", Granularity: "day", Mode: Online},
		Role: Candidate, Status: Suspended, ReviewedOn: directReview, Revision: "2026-12-30.20",
		Reason:   "黄金 API 首次匿名调用 HTTP 403，暂停联网，等来源确认访问条件",
		Evidence: "docs/sources/commodities.md#nbp",
	})
	add(Declaration{
		Path: Path{Source: "alberta", Market: "CA", Capability: "commodity.energy", Granularity: "month", Mode: Online},
		Role: Candidate, Status: Suspended, ReviewedOn: directReview, Revision: "2026-12-30.21",
		Reason:   "月度能源 CSV 首次匿名调用 HTTP 403，暂停联网，等来源确认访问条件",
		Evidence: "docs/sources/commodities.md#alberta",
	})
	add(Declaration{
		Path: Path{Source: "nbu", Market: "UA", Capability: "commodity.metals_reference", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.22",
		Conditions: "仅本人低频使用乌克兰国家银行公开的贵金属记账价，保留来源、计价单位、日期和署名，明确摘取和格式转换，不代替市场报价或转发",
		Evidence:   "docs/sources/commodities.md#nbu",
	})
	for _, path := range []Path{
		{Source: "tickflow", Market: "HK", Venue: "XHKG", Asset: "stock", Capability: "overseas.reported_close", Granularity: "day", Mode: Online},
		{Source: "tickflow", Market: "US", Venue: "XNAS", Asset: "stock", Capability: "overseas.reported_close", Granularity: "day", Mode: Online},
		{Source: "tickflow", Market: "US", Venue: "XNYS", Asset: "stock", Capability: "overseas.reported_close", Granularity: "day", Mode: Online},
	} {
		add(Declaration{
			Path: path, Role: Primary, Status: Approved, RequiredUse: PersonalResearch,
			ReviewedOn: "2026-12-31", Revision: "2026-12-31.142",
			Conditions: "本人非商业研究可在本人设备或个人服务器查询已核实场所和币种的港元或美元普通股已结束常规时段的日线原价，遵守匿名共享 IP 限额，不转发原始资料",
			Evidence:   "docs/sources/overseas.md#tickflow",
		})
	}
	for _, path := range []Path{
		{Source: "ashareapi", Market: "HK", Venue: "XHKG", Asset: "stock", Capability: "overseas.quote", Granularity: "day", Mode: Online},
		{Source: "ashareapi", Market: "US", Venue: "XNAS", Asset: "stock", Capability: "overseas.quote", Granularity: "day", Mode: Online},
		{Source: "ashareapi", Market: "US", Asset: "index", Capability: "overseas.quote", Granularity: "day", Mode: Online},
	} {
		add(Declaration{
			Path: path, Role: Primary, Status: Approved, RequiredUse: PersonalResearch,
			ReviewedOn: "2026-12-31", Revision: "2026-12-31.28",
			Conditions: "仅限已接受 AShareAPI 条款的本人非商业研究，按匿名脚本额度单标的查询五个已核代码的日级延迟价格，保留原报时效，不提额、建库、转发或向第三方展示",
			Evidence:   "docs/sources/overseas.md#ashareapi",
		})
	}
	for _, path := range []Path{
		{Source: "ashareapi", Market: "US", Venue: "COMEX", Asset: "future", Capability: "commodity.reported_day", Granularity: "day", Mode: Online},
		{Source: "ashareapi", Market: "US", Venue: "NYMEX", Asset: "future", Capability: "commodity.reported_day", Granularity: "day", Mode: Online},
	} {
		add(Declaration{
			Path: path, Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.29",
			Conditions: "仅限已接受 AShareAPI 条款的本人非商业研究，按匿名脚本额度读取 fuGC、fuCL、fuHG 品种日线，保留合约及量纲缺口，不提额、建库、转发或向第三方展示",
			Evidence:   "docs/sources/commodities.md#ashareapi",
		})
	}
}
