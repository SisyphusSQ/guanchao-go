package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func addLixinger(add func(Declaration)) {
	for _, spec := range []struct{ capability, grain, product string }{
		{"equity.capital_changes", "event", "股本变动"},
		{"equity.unlock_outlook", "snapshot", "预计限售解禁"},
	} {
		for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
			add(Declaration{
				Path: Path{Source: "lixinger", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: spec.capability, Granularity: spec.grain, Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.39",
				Conditions: "本人持有开放平台" + spec.product + "产品、所用环境和对应额度，仅个人非商业研究，单股查询，不代开通、共享或传播",
				Evidence:   "docs/sources/lixinger.md#lixinger",
			})
		}
	}
}
