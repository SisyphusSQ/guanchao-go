package admission

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func addIntraday(add func(Declaration)) {
	for _, p := range []struct{ source, capability, grain, terms string }{
		{"quantsonar", "stock.reported_limit_list", "day", "本人已获 PRO 或以上账户指定日整榜及人民币股票计量权限，单次一个榜别"},
		{"ashareapi", "stock.reported_breadth", "snapshot", "本人已接受匿名脚本条件和共享限额，仅当期汇总，不含全市场单券明细"},
	} {
		add(Declaration{
			Path: Path{Source: p.source, Market: model.MarketCN, Asset: model.AssetStock, Capability: p.capability, Granularity: p.grain, Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.66",
			Conditions: p.terms + "，仅本人设备或本人服务器个人非商业研究，不代开通、不共享或转发",
			Evidence:   "docs/market-breadth.md#" + p.source,
		})
	}
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		if venue != model.VenueBJSE {
			for _, p := range []struct{ source, capability, grain, terms string }{
				{"tickflow", "index.reported_quote", "snapshot", "已获对应沪深指数 REST 行情权益与查询额度，不含股票或推送"},
				{"ashareapi", "index.rolling_days", "day", "已接受匿名脚本条件及共享限额，仅两根日期级滚动日线"},
				{"ashareapi", "index.reported_intraday", "minute", "标准或以上账户有权查询对应沪深指数分时，确认条数计费"},
			} {
				add(Declaration{
					Path: Path{Source: p.source, Market: model.MarketCN, Venue: venue, Asset: model.AssetIndex, Capability: p.capability, Granularity: p.grain, Mode: Online},
					Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.65",
					Conditions: p.terms + "，仅本人设备或本人服务器个人非商业研究，不代开通、共享或转发",
					Evidence:   "docs/index-quotes.md#" + p.source,
				})
			}
		}
		for _, mode := range []struct{ grain, terms string }{
			{"minute", "当日开盘竞价分时，按次"},
			{"second", "指定交易日开盘竞价回放，按条"},
			{"snapshot", "开盘竞价量额，按次"},
		} {
			add(Declaration{
				Path: Path{Source: "ashareapi", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.opening_auction", Granularity: mode.grain, Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.64",
				Conditions: "专业版或以上本人已获" + mode.terms + "计费，限本人设备和服务器个人非商业研究，不共享或转发",
				Evidence:   "docs/opening-auction.md#ashareapi",
			})
		}
		add(Declaration{
			Path: Path{Source: "tickflow", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.reported_minute_history", Granularity: "minute", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.97",
			Conditions: "仅本人设备或个人服务器非商业研究，已核实账户历史分钟、证券、日期、周期及额度，不共享或转发，不含最新分时或推送",
			Evidence:   "docs/minute-history.md#tickflow",
		})
		book := func(source, terms string) {
			add(Declaration{
				Path: Path{Source: source, Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.reported_book", Granularity: "snapshot", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.62",
				Conditions: terms + "，限本人设备或本人服务器个人非商业研究，不代开通、共享或转发",
				Evidence:   "docs/reported-book.md#" + source,
			})
		}
		book("tickflow", "本人已获对应 A 股市场 REST 五档行情权限和额度，不含推送")
		if venue != model.VenueBJSE {
			book("ashareapi", "本人已获试用或以上账户沪深股票五档权限和额度，每次一只")
		}
		for _, product := range []struct{ source, terms string }{
			{"ashareapi", "标准或以上账户有权获取对应市场的单股分时，确认条数计费和当日或五日档"},
			{"tickflow", "本人已获对应 A 股市场日内分时权限和额度，单只最新交易日一分钟，不含推送"},
		} {
			add(Declaration{
				Path: Path{Source: product.source, Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.reported_intraday", Granularity: "minute", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.61",
				Conditions: product.terms + "，限本人设备或本人服务器个人非商业研究，不代开通、共享或转发",
				Evidence:   "docs/stock-minutes.md#" + product.source,
			})
		}
		add(Declaration{
			Path: Path{Source: "moomoo", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.latest_trades", Granularity: "tick", Mode: Online},
			Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.63",
			Conditions: "本人已获所在地区、运行环境、证券市场实时成交明细及行情读取授权，限本人研究，按账户和 IP 限频，不共享或转发",
			Evidence:   "docs/reported-trades.md#moomoo",
		})
		if venue != model.VenueBJSE {
			add(Declaration{
				Path: Path{Source: "ashareapi", Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Capability: "stock.large_trades", Granularity: "trade", Mode: Online},
				Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.63",
				Conditions: "本人机构版已获沪深单股分档大单明细权限，须核实页数及按条额度，限本人设备和服务器个人非商业研究，不共享或转发",
				Evidence:   "docs/reported-trades.md#ashareapi",
			})
		}
	}
	add(Declaration{
		Path: Path{Source: "ashareapi", Market: model.MarketCN, Capability: "sector.reported_board", Granularity: "snapshot", Mode: Online},
		Role: Primary, Status: Approved, RequiredUse: PersonalResearch, ReviewedOn: "2026-12-31", Revision: "2026-12-31.91",
		Conditions: "仅本人已获权的付费整表，须核对按体积计费和剩余额度，限本人设备或本人服务器个人非商业研究，不共享或转发",
		Evidence:   "docs/sector-board.md#ashareapi",
	})
}
