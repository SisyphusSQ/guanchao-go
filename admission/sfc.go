package admission

// 此项仅限香港证监会繁体通函 RSS，不能推及原文、新闻稿或其他系统。
func addSFC(add func(Declaration)) {
	add(Declaration{
		Path: Path{Source: "sfc", Market: "HK", Capability: "news.regulatory_circulars", Granularity: "event", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.130",
		Conditions: "本人确认香港证监会网站条款与运行环境后，低频订阅当期繁体通函索引，仅供本人私人阅览并保留版权通知。不含原文、历史库、外部展示、转发或商业用途",
		Evidence:   "docs/sources/sfc.md#sfc",
	})
}
