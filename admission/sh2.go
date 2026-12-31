package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addSH2(add func(Declaration)) {
	for _, e := range []struct{ capability, grain string }{{"stock.trade_details", "trade_detail"}, {"stock.ticks", "tick"}} {
		add(Declaration{
			Path: Path{Source: "sh2", Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Capability: e.capability, Granularity: e.grain, Mode: File},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.43",
			Conditions: "本人合法获取并有权本地核对的沪市股票成交文件，仅个人非商业研究。按通道、时段和实际版本区分单位依据，禁止自动下载和转发",
			Evidence:   "docs/sh2.md#sh2",
		})
	}
}
