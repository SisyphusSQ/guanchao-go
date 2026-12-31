package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addFunds(add func(Declaration)) {
	add(Declaration{
		Path: Path{Source: "lixinger", Market: model.MarketCN, Asset: model.AssetFund, Capability: "fund.reported_holdings", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.76",
		Conditions: "本人持有公募基金持仓及个人脚本环境权限，按账户额度用于个人非商业研究，单位和披露范围另核，不转发或再分发",
		Evidence:   "docs/fund-holdings.md#lixinger",
	})
	add(Declaration{
		Path: Path{Source: "lixinger", Market: model.MarketCN, Asset: model.AssetFund, Capability: "fund.reported_managers", Granularity: "snapshot", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.75",
		Conditions: "本人已确认基金经理名单产品、个人服务器或当前设备及账户额度，仅供本人非商业研究，任免版本另核，不作共享与分发",
		Evidence:   "docs/fund-managers.md#lixinger",
	})
	for _, spec := range []struct{ capability, name string }{
		{"fund.reference", "基金基础信息"},
		{"fund.profile", "基金概况"},
	} {
		add(Declaration{
			Path: Path{Source: "lixinger", Market: model.MarketCN, Asset: model.AssetFund, Capability: spec.capability, Granularity: "snapshot", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.71",
			Conditions: "本人持有理杏仁开放平台" + spec.name + "产品及运行环境、额度和个人非商业研究授权，不代开通、共享或传播",
			Evidence:   "docs/fund-reference.md#lixinger",
		})
	}
	for _, spec := range []struct{ capability, name string }{
		{"fund.reported_unit", "单位净值"},
		{"fund.reported_cumulative", "累计净值"},
	} {
		add(Declaration{
			Path: Path{Source: "lixinger", Market: model.MarketCN, Asset: model.AssetFund, Capability: spec.capability, Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.73",
			Conditions: "本人持有理杏仁开放平台公募基金" + spec.name + "产品及个人脚本运行环境、额度许可，仅供本人非商业研究，不代开通或转发",
			Evidence:   "docs/reported-nav.md#lixinger",
		})
	}
	add(Declaration{
		Path: Path{Source: "lixinger", Market: model.MarketCN, Asset: model.AssetFund, Capability: "fund.reported_size", Granularity: "day", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.74",
		Conditions: "本人持有基金份额及规模产品、个人脚本环境和额度许可，仅供非商业研究，单位、份额范围与留存权另核",
		Evidence:   "docs/fund-size.md#lixinger",
	})
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		add(Declaration{
			Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.reported_listing", Granularity: "snapshot", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.137",
			Conditions: "本人非商业研究可在本人设备或个人服务器直连免费标的接口，遵守共享 IP 限额，仅取沪深 ETF 当前场内标识，不转发原始资料",
			Evidence:   "docs/fund-reference.md#tickflow",
		})
		add(Declaration{
			Path: Path{Source: "asharehub", Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.reported_basket", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.78",
			Conditions: "本人已核实相应市场的 ETF 申赎篮子、个人服务器或当前设备及账户额度许可，限个人研究，不代替正式文件，不共享或分发",
			Evidence:   "docs/pcf-history.md#asharehub",
		})
		add(Declaration{
			Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.reported_close", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.77",
			Conditions: "本人非商业研究仅取已确认的沪深人民币 ETF 历史原价收盘，遵守匿名共享 IP 限额，仅本人本机留存，不分发",
			Evidence:   "docs/etf.md#tickflow",
		})
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.reported_holdings", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.76",
			Conditions: "本人持有沪深 ETF 持仓明细 portfolio 的 PRO 及个人脚本环境许可，按账户额度用于非商业研究，不共享或分发",
			Evidence:   "docs/fund-holdings.md#quantsonar",
		})
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.reported_size", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.74",
			Conditions: "本人持有人民币计价沪深 ETF 份额及规模产品 share_size、PRO 档及个人脚本环境许可，共享账号额度，仅供非商业研究，不共享或转发",
			Evidence:   "docs/fund-size.md#quantsonar",
		})
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.reported_nav", Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.73",
			Conditions: "本人持有沪深 ETF 净值产品 nav 的 PRO 档权限及个人脚本运行环境、额度许可，仅限个人非商业研究，不代购、共享或转发",
			Evidence:   "docs/reported-nav.md#quantsonar",
		})
		for _, spec := range []struct{ source, capability, grain, condition string }{
			{"ashareapi", "etf.reported_quote", "snapshot", "接受服务条款后按匿名出口脚本限制逐只核实 ETF 延迟快照"},
			{"ashareapi", "etf.reported_minute", "minute", "标准及以上本人账户明确获权相应 ETF 分时，核实时段及逐行预算"},
			{"tickflow", "etf.reported_quote", "snapshot", "本人账户明确获权相应市场和 ETF 实时报价，核实账户总额度，不含推送"},
		} {
			add(Declaration{
				Path: Path{Source: spec.source, Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: spec.capability, Granularity: spec.grain, Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.72",
				Conditions: spec.condition + "。仅本人设备或本人服务器上用于个人非商业研究，不转发、共享或代存原始数据",
				Evidence:   "docs/etf-quotes.md#" + spec.source,
			})
		}
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.reference", Granularity: "snapshot", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.71",
			Conditions: "本人已获 ETF 基础信息 basic、运行环境和额度许可，限个人非商业研究，不代开通、共享或传播",
			Evidence:   "docs/fund-reference.md#quantsonar",
		})
	}
}
