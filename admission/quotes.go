package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addReportedQuotes(add func(Declaration)) {
	add(Declaration{Path: Path{Source: "tickflow", Market: model.MarketCN, Asset: model.AssetStock, Capability: "stock.reported_market", Granularity: "snapshot", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.32", Evidence: "docs/reported-snapshot.md#tickflow",
		Conditions: "仅本人持有沪深北 A 股整池实时报价查询权益的账号按实际频控在受控设备或个人服务器读取。按账号合计，不自动升级、转发或存档"})
	add(Declaration{Path: Path{Source: "tickflow", Market: model.MarketCN, Asset: model.AssetStock, Capability: "stock.reported_batch", Granularity: "snapshot", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.31", Evidence: "docs/reported-batches.md#tickflow",
		Conditions: "仅本人受控设备或个人服务器以获相应沪深北市场和股票实时权益的账号每次读取最多五只。按账号合计，不转发、存档或批量请求标的池"})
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
