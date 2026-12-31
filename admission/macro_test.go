package admission

func reviewedMacro(p Path) bool {
	if p.Source == "massive" {
		return p.Market == "US" && (p.Venue == "XCEC" || p.Venue == "XNYM") && p.Asset == "future" && (p.Capability == "commodity.contract" || p.Capability == "commodity.session") && p.Granularity == "day" && p.Mode == Online
	}
	switch p {
	case Path{Source: "taifex", Market: "TW", Venue: "TAIFEX", Asset: "future", Capability: "commodity.daily_report", Granularity: "day", Mode: Online},
		Path{Source: "bea", Market: "US", Capability: "macro.release_schedule", Granularity: "event", Mode: Online},
		Path{Source: "ashareapi", Market: "US", Venue: "COMEX", Asset: "future", Capability: "commodity.reported_day", Granularity: "day", Mode: Online},
		Path{Source: "ashareapi", Market: "US", Venue: "NYMEX", Asset: "future", Capability: "commodity.reported_day", Granularity: "day", Mode: Online},
		Path{Source: "tickflow", Market: "HK", Venue: "XHKG", Asset: "stock", Capability: "overseas.reported_close", Granularity: "day", Mode: Online},
		Path{Source: "tickflow", Market: "US", Venue: "XNAS", Asset: "stock", Capability: "overseas.reported_close", Granularity: "day", Mode: Online},
		Path{Source: "tickflow", Market: "US", Venue: "XNYS", Asset: "stock", Capability: "overseas.reported_close", Granularity: "day", Mode: Online},
		Path{Source: "ashareapi", Market: "HK", Venue: "XHKG", Asset: "stock", Capability: "overseas.quote", Granularity: "day", Mode: Online},
		Path{Source: "ashareapi", Market: "US", Venue: "XNAS", Asset: "stock", Capability: "overseas.quote", Granularity: "day", Mode: Online},
		Path{Source: "ashareapi", Market: "US", Asset: "index", Capability: "overseas.quote", Granularity: "day", Mode: Online},
		Path{Source: "nbu", Market: "UA", Capability: "commodity.metals_reference", Granularity: "day", Mode: Online},
		Path{Source: "cnb", Market: "CZ", Capability: "fx.reference", Granularity: "day", Mode: Online},
		Path{Source: "ecb", Market: "EA", Capability: "fx.reference", Granularity: "day", Mode: Online},
		Path{Source: "nbs-nsdp", Market: "CN", Capability: "macro.nsdp", Granularity: "snapshot", Mode: Online},
		Path{Source: "nbs-rss", Market: "CN", Capability: "news.statistical_releases", Granularity: "event", Mode: Online},
		Path{Source: "nbs-rss", Market: "CN", Capability: "macro.indicators", Granularity: "event", Mode: Online},
		Path{Source: "nbs-rss", Market: "CN", Capability: "macro.credit_annual", Granularity: "event", Mode: Online},
		Path{Source: "treasury", Market: "US", Capability: "rate.treasury_par", Granularity: "day", Mode: Online},
		Path{Source: "treasury", Market: "US", Capability: "rate.treasury_real_par", Granularity: "day", Mode: Online}:
		return true
	}
	return false
}
