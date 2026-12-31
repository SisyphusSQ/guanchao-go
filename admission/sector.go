package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addSectorPrices(add func(Declaration)) {
	for _, product := range []struct{ capability, tier string }{{"sector.industry_flows", "基础版"}, {"sector.concept_flows", "专业版"}} {
		add(Declaration{
			Path: Path{Source: "top369", Market: model.MarketCN, Capability: product.capability, Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.82",
			Conditions: "本人已核实" + product.tier + "或以上对应产品、原始数据及后台环境许可，只用于个人盘后研究，不嵌入第三方系统、再分发或转售",
			Evidence:   "docs/sources/top369.md#top369",
		})
	}
	add(Declaration{
		Path: Path{Source: "quantsonar", Market: model.MarketCN, Capability: "sector.reported_metrics", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.42",
		Conditions: "仅限已获得 PRO 概念板块及运行环境授权的个人非商业研究，按账户额度查询单日原报，不转发、对外展示或建立共享库",
		Evidence:   "docs/sector-prices.md#quantsonar",
	})
	for _, spec := range []struct{ capability, grain, condition string }{
		{"sector.reported_quote", "snapshot", "匿名单板块延迟快照，约五分钟刷新，按出口 IP 共用脚本额度"},
		{"sector.reported_daily", "day", "匿名单板块日线，最多三十个公历日，按出口 IP 共用脚本额度"},
		{"sector.reported_minute", "minute", "须已获标准版或以上板块分时权限，核实按行计费及账户预算，不使用匿名额度"},
	} {
		add(Declaration{
			Path: Path{Source: "ashareapi", Market: model.MarketCN, Capability: spec.capability, Granularity: spec.grain, Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.42",
			Conditions: spec.condition + "。仅限本人接受条款后在自有设备或个人服务器进行非商业研究，不转发、对外展示或建立共享库",
			Evidence:   "docs/sector-prices.md#ashareapi",
		})
	}
}
