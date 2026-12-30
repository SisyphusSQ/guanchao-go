package admission

// 宏观统计按发布者、市场和频率逐项登记。不同机构的参考值和定盘价不共享准入。
func addMacro(add func(Declaration)) {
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
}
