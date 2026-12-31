package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func reviewedInformation(p Path) bool {
	if p.Source == "fed-rss" {
		return p == (Path{Source: "fed-rss", Market: "US", Capability: "news.fed_press", Granularity: "event", Mode: Online})
	}
	if p.Source == "sfc" {
		return p == (Path{Source: "sfc", Market: "HK", Capability: "news.regulatory_circulars", Granularity: "event", Mode: Online})
	}
	if p.Capability == "disclosure.reported_market_originals" {
		return p == (Path{Source: "hscloud", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_market_originals", Granularity: "day", Mode: Online})
	}
	if p.Source == "usgs-mcs" {
		return p == (Path{Source: "usgs-mcs", Market: "GLOBAL", Capability: "research.minerals_annual", Granularity: "year", Mode: Online}) ||
			p == (Path{Source: "usgs-mcs", Market: "GLOBAL", Capability: "research.minerals_document", Granularity: "pdf", Mode: Online})
	}
	if (p.Capability == "research.reported_list" || p.Capability == "research.reported_text") && (p.Asset == model.AssetStock || p.Asset == "") {
		return p == (Path{Source: "ashareapi", Market: model.MarketCN, Asset: p.Asset, Capability: p.Capability, Granularity: "event", Mode: Online})
	}
	if p.Capability == "research.reported_analyst" && (p.Venue == model.VenueXSHG || p.Venue == model.VenueXSHE || p.Venue == model.VenueBJSE) {
		return p == (Path{Source: "quantsonar", Market: model.MarketCN, Venue: p.Venue, Asset: model.AssetStock, Capability: "research.reported_analyst", Granularity: "event", Mode: Online})
	}
	if p.Venue == model.VenueXSHG || p.Venue == model.VenueXSHE {
		if p.Source == "hscloud" {
			return p.Market == model.MarketCN && p.Asset == model.AssetStock && p.Mode == Online &&
				(p.Capability == "disclosure.reported_originals" && p.Granularity == "day" ||
					(p.Capability == "disclosure.reported_text" || p.Capability == "disclosure.reported_location") && p.Granularity == "event")
		}
		if p.Capability == "research.reported_consensus" {
			return p == (Path{Source: "ashareapi", Market: model.MarketCN, Venue: p.Venue, Asset: model.AssetStock, Capability: "research.reported_consensus", Granularity: "snapshot", Mode: Online})
		}
		if p.Source == "asharehub" && (p.Capability == "interaction.reported_surveys" || p.Capability == "interaction.reported_participants") {
			return p == (Path{Source: "asharehub", Market: model.MarketCN, Venue: p.Venue, Asset: model.AssetStock, Capability: p.Capability, Granularity: "day", Mode: Online})
		}
		return p == (Path{Source: "meoz", Market: model.MarketCN, Venue: p.Venue, Asset: model.AssetStock, Capability: "interaction.reported_qa", Granularity: "day", Mode: Online})
	}
	return p == (Path{Source: "ashareapi", Market: "GLOBAL", Capability: "news.reported_flash", Granularity: "event", Mode: Online}) ||
		p == (Path{Source: "meoz", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_day", Granularity: "day", Mode: Online}) ||
		p == (Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "news.reported_stocks", Granularity: "event", Mode: Online}) ||
		p == (Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_stock", Granularity: "event", Mode: Online}) ||
		p == (Path{Source: "ashareapi", Market: model.MarketCN, Asset: model.AssetStock, Capability: "disclosure.reported_detail", Granularity: "event", Mode: Online})
}
