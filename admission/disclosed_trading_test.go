package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func reviewedDisclosedTrading(p Path) bool {
	shsz := p.Venue == model.VenueXSHG || p.Venue == model.VenueXSHE
	if p.Capability == "stock.reported_level2_trades" {
		return p == (Path{Source: "meoz", Market: model.MarketCN, Venue: p.Venue, Asset: model.AssetStock, Capability: "stock.reported_level2_trades", Granularity: "tick", Mode: Online}) && (shsz || p.Venue == model.VenueBJSE)
	}
	if p.Market != model.MarketCN || p.Asset != model.AssetStock || p.Mode != Online || p.Granularity != "day" {
		return false
	}
	switch p.Capability {
	case "signal.reported_monitor":
		return p.Source == "meoz" && shsz
	case "flow.reported_listing", "flow.reported_seat", "flow.reported_block":
		return p.Source == "asharehub" && shsz || p.Source == "quantsonar" && (shsz || p.Venue == model.VenueBJSE)
	}
	return false
}
