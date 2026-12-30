package admission

func reviewedMacro(p Path) bool {
	return p == (Path{Source: "ecb", Market: "EA", Capability: "fx.reference", Granularity: "day", Mode: Online})
}
