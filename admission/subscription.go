package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addSubscription(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		for _, topic := range []string{"quotes", "depth"} {
			condition := "仅限本人已获该市场及证券 WebSocket 推送权益的人民币股票，按账号总额度在本人设备或个人服务器直连，不转发、不存档"
			if topic == "depth" {
				condition += "，须另有对应市场深度权限"
			}
			add(Declaration{
				Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "subscription." + topic, Granularity: "event", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-30", Revision: "2026-12-30.12", Conditions: condition, Evidence: "docs/tickflow-push.md#tickflow",
			})
		}
	}
}
