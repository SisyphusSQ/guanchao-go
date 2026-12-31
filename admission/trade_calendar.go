package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addTradeCalendar(add func(Declaration)) {
	add(Declaration{
		Path: Path{Source: "ashareapi", Market: model.MarketCN, Capability: "calendar.trade_dates", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.30",
		Evidence:   "docs/cn-calendar.md#ashareapi",
		Conditions: "仅本人自行接受条款后，在本人设备或个人服务器按匿名脚本额度核对 A 股统一开休市原报。限个人非商业研究，不转发、对外展示或建库，不用作场所时段",
	})
}
