package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addQuantSonar(add func(Declaration)) {
	for _, spec := range []struct{ capability, grain, product, revision string }{
		{"security.stock_reference", "snapshot", "FREE 股票资料", "2026-12-31.33"},
		{"finance.reported_forecast", "report", "PRO 业绩预告", "2026-12-31.38"},
		{"finance.reported_express", "report", "PRO 业绩快报", "2026-12-31.38"},
		{"finance.reported_indicators", "report", "PRO 财务指标", "2026-12-31.47"},
		{"margin.reported_detail", "day", "PRO 融资融券明细", "2026-12-31.85"},
		{"flow.reported_security", "day", "PRO 个股资金流向", "2026-12-31.81"},
		{"finance.reported_valuation", "day", "PRO 每日估值", "2026-12-31.47"},
		{"holder.reported_households", "report", "PRO 股东户数", "2026-12-31.48"},
		{"equity.reported_holder_trades", "event", "PRO 重要股东增减持", "2026-12-31.49"},
		{"finance.main_business", "report", "PRO 主营业务构成", "2026-12-31.33"},
		{"finance.income_statement", "report", "PRO 利润表", "2026-12-31.36"},
		{"finance.cash_flow", "report", "PRO 现金流量表", "2026-12-31.37"},
		{"finance.balance_sheet", "report", "PRO 资产负债表", "2026-12-31.34"},
	} {
		for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
			add(Declaration{
				Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Capability: spec.capability, Granularity: spec.grain, Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: spec.revision,
				Conditions: "本人已获 " + spec.product + " 及对应运行环境权限，仅限个人非商业研究，单股查询，不试用、不转发或建共享库",
				Evidence:   "docs/sources/quantsonar.md#quantsonar",
			})
		}
	}
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "equity.dividends", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.18",
			Conditions: "本人已获 PRO 或以上对应分红产品及运行环境权限，只做个人非商业研究，按单只股票查询，不试用、转售、转发或建共享库",
			Evidence:   "docs/sources/quantsonar.md#quantsonar",
		})
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "finance.disclosure_dates", Granularity: "event", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: directReview, Revision: "2026-12-30.27",
			Conditions: "本人已获 PRO 或以上财报披露日历及运行环境权限，只做个人非商业研究，按单只股票查询，不试用、转售、转发或建共享库",
			Evidence:   "docs/sources/quantsonar.md#quantsonar",
		})
	}
	for _, product := range []struct {
		market            model.Market
		venue             model.Venue
		asset             model.AssetClass
		capability, terms string
	}{
		{"CN_HK", "", "", "flow.connect_funds", "四通道资金原报，金额定义未核"},
		{model.MarketCN, model.VenueXSHG, model.AssetStock, "flow.northbound_holdings", "单只沪股通持股，按实际披露频率"},
		{model.MarketCN, model.VenueXSHE, model.AssetStock, "flow.northbound_holdings", "单只深股通持股，按实际披露频率"},
		{"HK", "XHKG", model.AssetStock, "flow.southbound_holdings", "单只港股沪深两通道的持股，确认精确原码和 T+1 滞后"},
	} {
		add(Declaration{
			Path: Path{Source: "quantsonar", Market: product.market, Venue: product.venue, Asset: product.asset, Capability: product.capability, Granularity: "day", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.86",
			Conditions: "本人已获 PRO 或以上 " + product.terms + " 及运行环境权限，仅本人非商业研究，不试用、不共享或转发",
			Evidence:   "docs/connect-reports.md#quantsonar",
		})
	}
}
