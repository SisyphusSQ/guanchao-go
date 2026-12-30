package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func reviewedInformation(p Path) bool {
	return p == (Path{Source: "meoz", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_day", Granularity: "day", Mode: Online}) ||
		p == (Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "news.reported_stocks", Granularity: "event", Mode: Online}) ||
		p == (Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_stock", Granularity: "event", Mode: Online}) ||
		p == (Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_detail", Granularity: "event", Mode: Online})
}
