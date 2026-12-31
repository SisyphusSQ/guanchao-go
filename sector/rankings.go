package sector

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// RankingQuery 按业务日和可知时刻选版。Codes 留空取该层全部板块。
// 不查资金时只需 Day 当天的行情，查资金时每个开市日均需收盘截面。
type RankingQuery struct {
	Key    Key
	Level  int
	Codes  []string
	Day    model.Date
	AsOf   time.Time
	Frames []RankingFrame
	Flow   *RankingFlow
}

// RankingFrame 接收 stock.QuerySnapshot 的同版结果。Published 填该快照实际可用的时间，
// Close 只能由有收盘依据的来源明确指定。盘中截面必须指定报价有效下界 FreshSince。
type RankingFrame struct {
	Quotes    stock.Snapshot
	Published model.Publication
	Close     bool
}

// RankingFlow 指定同一来源、原发布方和单一成交档。Start 留空只查当日。
// Calendars 覆盖所选证券的场所，日历须能确认相同的开市日序列。
type RankingFlow struct {
	Start      model.Date
	Selection  guanchao.Selection
	Publisher  string
	Definition flow.OrderDefinition
	Calendars  map[model.Venue]*calendar.Calendar
}

// Rankings 的 Days 按日期升序，Boards 和 Window 按板块代码升序。
// 排名为 1 起的竞争排名，0 表示未排名。Union 只覆盖被选板块的去重并集。
type Rankings struct {
	Source string
	AsOf   time.Time
	Days   []RankingDay
	Flow   *RankingFlow
	Window []FlowRank
	Union  *FlowTotal
}

// RankingDay 保留当天档案、成员缺口与行情窗口。没提供快照时 Quotes 为空。
type RankingDay struct {
	Header
	Day    model.Date
	Issues []Issue
	Quotes *QuoteBasis
	Boards []Board
	Union  Board
}

// QuoteBasis 标识本日未复权报价的版本、采样范围与披露依据。
type QuoteBasis struct {
	Source    string
	Method    model.Method
	Window    stock.QuoteWindow
	Published model.Publication
	Close     bool
}

// Board 记录同级板块内去重的成员。Leaders 仅列最高正涨幅的全部并列证券。
// Mean 是有效涨跌幅的等权均值，以比例表示。部分样本可查看均值和领涨股，不参与排名。
type Board struct {
	Node
	Samples                          []*Sample
	Up, Down, Flat, Halted, Unpriced int
	Leaders                          []security.ID
	Mean                             *model.Decimal
	Rank                             int
	Flow                             *FlowTotal
}

// Sample 引用输入报价，且在同日不同板块和并集间共享，按只读使用。Rate 为空时查看交易状态及报价缺口。
// Flow 保留该日独立查询的原记录和成交额。FlowErr 非空的净额不能进入交集。
type Sample struct {
	Member
	Quote    stock.QuoteItem
	QuoteGap QuoteGap
	Rate     *model.Decimal
	Flow     *flow.SecurityFlowReport
	FlowErr  error
}

// QuoteGap 补充 Quote.Status 无法表示的未入选原因。
type QuoteGap string

const (
	NoSnapshot  QuoteGap = "no_snapshot"
	NoPrice     QuoteGap = "no_price"
	NoRate      QuoteGap = "no_rate"
	OutOfWindow QuoteGap = "out_of_window"
	NotTrading  QuoteGap = "not_trading"
)

// FlowRank 按日使用当日生效的成员，窗口中同一证券可在不同日计入不同板块。
type FlowRank struct {
	Node
	FlowTotal
}

// FlowTotal 的计数单位为证券日。Members 包含停牌，另外四类互斥且排除停牌。
// Net 和 Turnover 是交集中已知金额的小计，均以主币计。WithTurnover 是后者的实际样本数。
// Share 只在所有交集样本都有成交额且合计非零时计算。部分覆盖时这些数值仅代表可见子集。
type FlowTotal struct {
	Members, Halted                       int
	Matched, QuoteOnly, FlowOnly, Neither int
	WithTurnover                          int
	Net, Turnover, Share                  *model.Decimal
	NetRank, ShareRank                    int
}
