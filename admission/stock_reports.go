package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addStockReports(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		report := func(task, revision, conditions string) {
			add(Declaration{
				Path: Path{Source: "meoz", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: task, Granularity: "day", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: revision,
				Conditions: "本人已核猫爪指定产品、节点、证券身份、个人服务器使用及共享预算。" + conditions + "。不含留存、展示和分发权",
				Evidence:   "docs/sources/meoz-stocks.md#meoz",
			})
		}
		report("security.reported_listing", "2026-12-31.100", "单券所报上市状态与日期，不能回填当时可知状态")
		report("security.reported_names", "2026-12-31.100", "单券公告日区间名称段，逐券可用性、生效及历史版本另核")
		report("security.reported_st", "2026-12-31.101", "单券单日裸码标记，需核当日代码有效性，不能由此确认警示实施或撤销")
		report("security.reported_suspension", "2026-12-31.102", "单券单日停复牌裸码原报，当日身份和停牌原因、实际恢复需独立核实")
		report("security.reported_new_share", "2026-12-31.103", "历史库单券申购日及中签、缴款、上市日期，计划、变更与实际执行另核")
	}
}
