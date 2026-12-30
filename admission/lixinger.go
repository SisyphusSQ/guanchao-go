package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func addLixinger(add func(Declaration)) {
	for _, spec := range []struct{ capability, grain, product, revision string }{
		{"holder.reported_numbers", "report", "股东人数", "2026-12-31.48"},
		{"holder.reported_major", "report", "前十大股东", "2026-12-31.48"},
		{"holder.reported_unrestricted", "report", "前十大流通股东", "2026-12-31.48"},
		{"equity.reported_major_changes", "event", "大股东增减持", "2026-12-31.49"},
		{"equity.reported_executive_changes", "event", "高管增减持", "2026-12-31.49"},
		{"equity.reported_pledges", "event", "股权质押", "2026-12-31.49"},
		{"equity.reported_allotments", "event", "配股", "2026-12-31.70"},
		{"equity.capital_changes", "event", "股本变动", "2026-12-31.39"},
		{"equity.unlock_outlook", "snapshot", "预计限售解禁", "2026-12-31.39"},
	} {
		for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
			add(Declaration{
				Path: Path{Source: "lixinger", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: spec.capability, Granularity: spec.grain, Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: spec.revision,
				Conditions: "本人持有开放平台" + spec.product + "产品、所用环境和对应额度，仅个人非商业研究，单股查询，不代开通、共享或传播",
				Evidence:   "docs/sources/lixinger.md#lixinger",
			})
		}
	}
}
