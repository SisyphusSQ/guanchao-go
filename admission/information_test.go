package admission

import "github.com/SisyphusSQ/guanchao-go/model"

func reviewedInformation(p Path) bool {
	return p == (Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "news.reported_stocks", Granularity: "event", Mode: Online})
}
