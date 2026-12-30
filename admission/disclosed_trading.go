package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func addDisclosedTrading(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		for _, source := range []string{"asharehub", "quantsonar"} {
			if source == "asharehub" && venue == model.VenueBJSE {
				continue
			}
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
