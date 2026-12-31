package flow

import (
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// TradingDayQuery 指定已核人民币计量及当时证券身份的单券、单个来源交易日。
// Day 不是公告日或统计窗口起日，实际开市和披露覆盖另核。
type TradingDayQuery struct {
	ID           model.InstrumentID
	Day          model.Date
	ConfirmedCNY bool
}

func (q TradingDayQuery) scope() (guanchao.Scope, error) {
	if !q.ConfirmedCNY || q.ID.Validate() != nil || q.ID.Market != model.MarketCN || q.ID.Asset != model.AssetStock ||
		len(q.ID.Code) != 6 || strings.Trim(q.ID.Code, "0123456789") != "" || q.Day.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if q.ID.Venue != model.VenueBJSE && !ashare.InSHSZRange(q.ID) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	today, err := model.DateAt(time.Now(), "Asia/Shanghai")
	if err != nil || q.Day > today {
		return guanchao.Scope{}, model.ErrNotCovered
	}
	return stockScope(q.ID.Venue, dayRange(q.Day), q.ID)
}

// TradingRow 保存一次响应内的原码和位置。Row 从 1 开始，不能当作跨次披露标识。
type TradingRow struct {
	ID           model.InstrumentID
	Symbol, Zone string
	Day          model.Date
	Row          int
}

// ReportedListing 是上榜统计行。LAmount 含义依供应商而异，保留原数；
// Computed 按同一行的来源口径复算，有缺项时为空。不能按名称拼接到席位。
type ReportedListing struct {
	TradingRow
	Name, Reason                          string
	Close, ChangePercent, TurnoverPercent *model.Decimal
	Amount, Buy, Sell, LAmount            *model.Value
	LAmountBasis                          string
	Computed                              *model.Decimal
}

// ReportedSeat 保留一条席位披露，未核实方向或分类时 Side 为空、Kind 为 SeatUnknown。
// 比例单位按 PercentRates 确认。Net 仅为本行买减卖，不是跨榜累计。
type ReportedSeat struct {
	TradingRow
	Name, Reason, SideCode string
	Side                   Side
	Kind                   SeatKind
	Amounts                Amounts
	BuyRate, SellRate      *model.Decimal
	PercentRates           bool
	Net                    *model.Decimal
}

var listingEP = guanchao.NewEndpoint[TradingDayQuery, ReportedListing]("flow.reported_listing", TradingDayQuery.scope)
var seatEP = guanchao.NewEndpoint[TradingDayQuery, ReportedSeat]("flow.reported_seat", TradingDayQuery.scope)

// ReportedListingEndpoint 查单券交易日的龙虎榜统计原报。
func ReportedListingEndpoint() *guanchao.Endpoint[TradingDayQuery, ReportedListing] {
	ep := *listingEP
	return &ep
}

// ReportedSeatEndpoint 查单券交易日的原始席位行，不按名称或榜单自动求和。
func ReportedSeatEndpoint() *guanchao.Endpoint[TradingDayQuery, ReportedSeat] {
	ep := *seatEP
	return &ep
}

// SeatProof 由调用方依据原榜、正式披露和交易日历提供。
// 同一事实跨原因及双向上榜须给相同 Fact，不得按响应行号、名称或金额臆造。
type SeatProof struct {
	Key       BoardKey
	Published model.Publication
	Expected  Depth
	Fact      string
	Side      Side
	Rank      int
	Kind      SeatKind
	Anonymous bool
}

// BoardInput 按已确认的事件和席位身份将当前原报转换为一个榜单片段。
// 汇总前仍需由 QuerySeats 或 QueryLeaders 核对可见性、冲突和缺位。
func (s ReportedSeat) BoardInput(p SeatProof) (BoardInput, error) {
	if !p.Key.valid() || p.Key.Currency != model.CurrencyCNY || p.Key.Kind == InstitutionWindow || strings.TrimSpace(s.Reason) == "" {
		return BoardInput{}, model.ErrInvalidRequest
	}
	if p.Key.ID != s.ID || p.Key.Period.End != s.Day || s.Side != "" && s.Side != p.Side || s.Kind != SeatUnknown && s.Kind != p.Kind || s.Kind == Institution && s.Name == "机构专用" && !p.Anonymous {
		return BoardInput{}, ErrBoardConflict
	}
	if err := checkDisclosureDate(p.Published, s.Day); err != nil {
		return BoardInput{}, err
	}
	row := SeatInput{Fact: p.Fact, Name: s.Name, Kind: p.Kind, Anonymous: p.Anonymous, Side: p.Side, Rank: p.Rank, Amounts: s.Amounts.clone()}
	b := BoardInput{Key: p.Key, Published: p.Published, Expected: p.Expected, Reason: s.Reason, Seats: []SeatInput{row}}
	event := newEvent(p.Key)
	if err := event.add(b, model.Provenance{}); err != nil {
		return BoardInput{}, err
	}
	m := event.Seats[0].Money
	if d := number(m.ReportedNet); d != nil && m.Net != nil && m.Net.Cmp(*d) != 0 {
		return BoardInput{}, ErrBoardConflict
	}
	return b, nil
}
