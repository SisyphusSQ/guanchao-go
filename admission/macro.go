package admission

// 宏观统计按发布者、市场和频率逐项登记。不同机构的参考值和定盘价不共享准入。
func addMacro(add func(Declaration)) {
	add(Declaration{
		Path: Path{Source: "ecb", Market: "EA", Capability: "fx.reference", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.11",
		Conditions: "仅本人低频读取 ECB 自行发布的欧元参考价 XML，注明 ECB 来源，原始统计和元数据保持不变，另列用户换算，限信息用途",
		Evidence:   "docs/sources/ecb.md#ecb",
	})
}
