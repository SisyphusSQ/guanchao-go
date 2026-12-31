package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func reviewedStockReport(p Path) bool {
	if p.Market != model.MarketCN || p.Asset != model.AssetStock || p.Source != "meoz" || p.Granularity != "day" || p.Mode != Online {
		return false
	}
	switch p.Capability {
	case "security.reported_listing", "security.reported_names", "security.reported_st", "security.reported_suspension", "security.reported_new_share":
		return p.Venue == model.VenueXSHE || p.Venue == model.VenueXSHG || p.Venue == model.VenueBJSE
	}
	return false
}
