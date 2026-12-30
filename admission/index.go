package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func addIndex(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		for _, capability := range []string{"index.list", "index.detail"} {
			add(Declaration{
				Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetIndex, Capability: capability, Granularity: "snapshot", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.17",
				Conditions: "本人非商业研究，按出口 IP 总限额在本人设备或个人服务器直连免费标的接口，仅限当前指数场所标识，禁止转发原始资料",
				Evidence:   "docs/index-directory.md#tickflow",
			})
		}
	}
}
