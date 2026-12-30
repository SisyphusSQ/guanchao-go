package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func addReportedQuotes(add func(Declaration)) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		path := Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.reported_quote", Granularity: "snapshot", Mode: Online}
		add(Declaration{Path: path, Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.26", Evidence: "docs/reported-quote.md#tickflow",
			Conditions: "仅本人受控设备或个人服务器以已获对应市场和标的实时权益的账号逐只读取 REST 报价。按账号总量计，不转发、不存档，不继承推送或历史数据权利"})
		if venue == model.VenueBJSE {
			continue
		}
		path.Source = "ashareapi"
		add(Declaration{Path: path, Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.25", Evidence: "docs/reported-quote.md#ashareapi",
			Conditions: "仅本人确认条款后在本人设备或个人服务器按匿名脚本额度逐只读取沪深人民币 A 股延迟参照。限个人非商业研究，不向第三方展示、转发或存档"})
	}
}
