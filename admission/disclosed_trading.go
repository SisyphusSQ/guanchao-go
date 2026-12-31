package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addDisclosedTrading(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "meoz", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.reported_level2_trades", Granularity: "tick", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.98",
			Conditions: "本人已核历史逐笔产品、具体市场与交易日、后台环境及额度，单券逐页查询，含撤单，成交口径另核。限本人非商业研究，不含留存、展示或分发权",
			Evidence:   "docs/sources/meoz-level2.md#meoz",
		})
		if venue != model.VenueBJSE {
			add(Declaration{
				Path: Path{Source: "meoz", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "signal.reported_monitor", Granularity: "day", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.87",
				Conditions: "本人已核日内交易监管产品、沪深单券、个人服务器条件和共享预算。风险提示及严重异常波动原报，正式监管认定另核。不含留存、展示或分发权",
				Evidence:   "docs/moves.md#meoz",
			})
		}
		for _, source := range []string{"asharehub", "quantsonar"} {
			if source == "asharehub" && venue == model.VenueBJSE {
				continue
			}
			add(Declaration{
				Path: Path{Source: source, Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "flow.reported_block", Granularity: "day", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.84",
				Conditions: "本人已确认大宗交易产品、个人服务器用途及共享预算。单券单日原报，计量、逐笔身份、公开时间及收盘参照须分别确认。不含留存、展示或分发授权",
				Evidence:   "docs/flow-blocks.md#" + source,
			})
			for _, task := range []string{"flow.reported_listing", "flow.reported_seat"} {
				add(Declaration{
					Path: Path{Source: source, Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: task, Granularity: "day", Mode: Online},
					Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.83",
					Conditions: "本人已核明示榜单或席位产品、个人服务器条件及共享预算。仅查单券单日原报，统计区间、披露与席位标识另证，不含留存、展示或转发权",
					Evidence:   "docs/flow-seats.md#" + source,
				})
			}
		}
	}
}
