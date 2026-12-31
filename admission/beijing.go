package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addBeijingBars(add func(Declaration)) {
	for _, period := range []string{"day", "week", "month"} {
		standard := "stock.bars"
		if period == "day" {
			standard = "stock.daily"
		}
		for _, capability := range []string{"stock.reported_bars", standard} {
			add(Declaration{
				Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Capability: capability, Granularity: period, Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.35",
				Conditions: "本人非商业研究，按出口 IP 总限额在本机及本人服务器直连。限 2025-10-09 起逐券确认的北市 920 人民币 A 股，单位未证仅核原数，标准查询须分周期提供量额依据，禁止转发",
				Evidence:   "docs/beijing-bars.md#tickflow",
			})
		}
	}
}
