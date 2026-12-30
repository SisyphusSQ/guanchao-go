package admission

func reviewedMacro(p Path) bool {
	switch p {
	case Path{Source: "nbu", Market: "UA", Capability: "commodity.metals_reference", Granularity: "day", Mode: Online},
		Path{Source: "ecb", Market: "EA", Capability: "fx.reference", Granularity: "day", Mode: Online},
		Path{Source: "nbs-rss", Market: "CN", Capability: "macro.indicators", Granularity: "event", Mode: Online},
		Path{Source: "nbs-rss", Market: "CN", Capability: "macro.credit_annual", Granularity: "event", Mode: Online},
		Path{Source: "treasury", Market: "US", Capability: "rate.treasury_par", Granularity: "day", Mode: Online},
		Path{Source: "treasury", Market: "US", Capability: "rate.treasury_real_par", Granularity: "day", Mode: Online}:
		return true
	}
	return false
}
