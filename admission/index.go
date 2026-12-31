package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addIndex(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetIndex, Capability: "index.reported_daily", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.40",
			Conditions: "本人非商业研究，在本人设备或个人服务器按出口 IP 总限额直连免费日线，限已核实身份区间的沪深北指数，原始量额单位和统计范围待核，禁止转发原始资料",
			Evidence:   "docs/index-history.md#tickflow",
		})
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
