// Package flow 查询上榜席位、大宗交易、两融、股东持仓、分档资金流与互联互通披露。
// 只在有明确依据时合并同一事实。
package flow

import (
	"errors"
	"regexp"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// BoardKind 区分原榜与另行披露的统计窗口。
type BoardKind string

const (
	DailyBoard    BoardKind = "daily"
	MultiDayBoard BoardKind = "multi_day"
	// InstitutionWindow 只表示披露方另行汇总的机构动向，不能当作多日榜或单个席位。
	InstitutionWindow BoardKind = "institution_window"
)

// SeatKind 取自原始席位分类。不根据名称或交易风格推断主体。
type SeatKind string

const (
	Branch      SeatKind = "branch"
	Institution SeatKind = "institution"
	OtherSeat   SeatKind = "other"
	SeatUnknown SeatKind = "unknown"
)

// Side 表示排名所在的买榜或卖榜，不能用于推断另一侧金额。
type Side string

const (
	BuySide  Side = "buy"
	SellSide Side = "sell"
)

// BoardKey 是同一来源内的事件标识。Period.End 为上榜或统计截止交易日。
// Scope 是公开且可核对的统计口径编号，例如竞价交易。原因不参与事件身份。
type BoardKey struct {
	ID       model.InstrumentID
	Kind     BoardKind
	Period   model.DateRange
	Scope    string
	Currency model.Currency
}

// Amounts 是席位或机构汇总的买入、卖出及实报净额。缺列留空。
type Amounts struct {
	Buy, Sell, ReportedNet *model.Value
}

// SeatInput 是原始榜上的一行。Fact 是事件内可复核的稳定事实标识。
// 同一事实跨原因或双榜出现时复用 Fact。匿名标记独立于机构属性。
type SeatInput struct {
	Fact      string
	Name      string
	Kind      SeatKind
	Anonymous bool
	Side      Side
	Rank      int
	Amounts   Amounts
}

// Depth 是来源明确应有的排名数。零表示未知，不能由末行推断完整性。
type Depth struct{ Buy, Sell int }

// BoardInput 是一个上榜原因和相应席位。多页可拆分 Seats 并重复相同表头。
// TradingAmount 和 TradingVolume 只填该证券在同口径统计窗口内的完整成交额和股数。
// Institutions 是另行实报的机构合计，不加入席位计数。
type BoardInput struct {
	Key                          BoardKey
	Reason                       string
	Published                    model.Publication
	Expected                     Depth
	Seats                        []SeatInput
	TradingAmount, TradingVolume *model.Value
	Institutions                 *Amounts
}

// Money 保留原始单位与换算。Net 仅在两侧均为实数时由买入减卖出得到。
// ReportedNet 独立保留，即使无法复算。
type Money struct {
	Buy, Sell, ReportedNet *model.Conversion
	Net                    *model.Decimal
}

// Rank 表示同一事实与原榜的一次关联。筛选和归并均不改变名次。
type Rank struct {
	Reason string
	Side   Side
	Number int
	Meta   model.Provenance
	// Original 保留该榜位的原始字段，避免把其他榜位补齐的金额当作本行实报。
	Original Amounts
}

// Seat 是去重后的一个披露事实，同名不等于同一事实。
type Seat struct {
	Fact      string
	Name      string
	Kind      SeatKind
	Anonymous bool
	Money     Money
	Ranks     []Rank
}

// RankGap 为当前原因缺少的原榜排名闭区间。
type RankGap struct {
	Side        Side
	First, Last int
}

// Reason 记录原披露与筛选前的缺行证据。
type Reason struct {
	Text      string
	Published model.Publication
	Expected  Depth
	Gaps      []RankGap
	Meta      model.Provenance
}

// Leader 是一个证券在同口径、同周期内的一次披露事实。
type Leader struct {
	Key                          BoardKey
	Reasons                      []Reason
	Seats                        []Seat
	TradingAmount, TradingVolume *model.Conversion
	Institutions                 *Money
}

// SeatFilter 各条件取交集。名称、原因按原文精确匹配。Side 与 Rank 匹配原始榜位。
type SeatFilter struct {
	Board     BoardKind
	Reason    string
	Kind      SeatKind
	Name      string
	Side      Side
	Rank      int
	Anonymous *bool
}

// LeaderRequest 按上榜交易日或统计截止日的闭区间查询。AsOf 是可见信息截止时点。
// 市场入口的 Venue 留空时固定核对沪深北。单票入口按证券所属场所查询。
type LeaderRequest struct {
	Dates  model.DateRange
	AsOf   time.Time
	Venue  model.Venue
	Filter SeatFilter
}

// Subtotal 只合计有数值的记录。Known 为 nil 表示没有可加项。
type Subtotal struct {
	Known   *model.Decimal
	Missing int
}

// SeatTotal 仅合并统计窗口和口径完全相同的事件。Buy 和 Sell 取去重席位的双边金额，
// RankedBuy 和 RankedSell 各取上对应榜的那一侧。TradingAmount 独立合计所选证券的完整成交额。
type SeatTotal struct {
	Period                           model.DateRange
	Board                            BoardKind
	Scope                            string
	Currency                         model.Currency
	Events, Seats                    int
	KnownDepth                       bool
	Buy, Sell, RankedBuy, RankedSell Subtotal
	Net                              *model.Decimal
	TradingAmount                    Subtotal
}

// VenueReport 逐场所给出覆盖与失败范围。
type VenueReport struct {
	Venue        model.Venue
	Meta         *model.Provenance
	Completeness model.Completeness
	Failures     []model.Failure
}

// LeaderReport 同时返回过滤后的事件和可追溯的原始重复、冲突证据。
// Totals 为本地汇总。未披露、部分覆盖或不同统计窗口不能当作全市场净流量。
type LeaderReport struct {
	Request    LeaderRequest
	Instrument *model.InstrumentID
	Result     model.Result[Leader]
	Venues     []VenueReport
	Totals     []SeatTotal
	Duplicates []BoardInput
	Conflicts  [][]BoardInput
	Invalid    []BoardInput
}

var (
	// ErrRankGap 表示应披露的部分原始排名缺行。
	ErrRankGap = errors.New("missing disclosed seat rank")
	// ErrBoardConflict 同一事实的原始证据矛盾。
	ErrBoardConflict = errors.New("conflicting board evidence")
	// ErrBoardCoverage 仅覆盖披露的部分榜单。
	ErrBoardCoverage = errors.New("incomplete board coverage")
	label            = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

func validVenue(v model.Venue) bool {
	return v == model.VenueXSHG || v == model.VenueXSHE || v == model.VenueBJSE
}

func (k BoardKey) valid() bool {
	if !validVenue(k.ID.Venue) || k.ID.Validate() != nil || k.ID.Asset != model.AssetStock || k.Period.Validate() != nil ||
		!label.MatchString(k.Scope) || k.Currency.Validate() != nil {
		return false
	}
	switch k.Kind {
	case DailyBoard:
		return k.Period.Start == k.Period.End
	case MultiDayBoard:
		return k.Period.Start < k.Period.End
	case InstitutionWindow:
		return true
	}
	return false
}

func (k SeatKind) valid() bool {
	return k == Branch || k == Institution || k == OtherSeat || k == SeatUnknown
}

func (f SeatFilter) valid() bool {
	return (f.Board == "" || f.Board == DailyBoard || f.Board == MultiDayBoard || f.Board == InstitutionWindow) &&
		(f.Kind == "" || f.Kind.valid()) && (f.Side == "" || f.Side == BuySide || f.Side == SellSide) && f.Rank >= 0
}

func number(c *model.Conversion) *model.Decimal {
	if c == nil {
		return nil
	}
	return c.Normalized.Number
}

func convert(v *model.Value, currency model.Currency, signed bool) (*model.Conversion, error) {
	if v == nil {
		return nil, nil
	}
	unit := model.UnitCurrency
	if currency == "" {
		unit = model.UnitShare
		if v.Unit != model.UnitShare && v.Unit != model.UnitTenThousandShares {
			return nil, model.ErrUnitMismatch
		}
	}
	c, err := v.Convert(unit, nil)
	if err != nil {
		return nil, err
	}
	if c.Normalized.Currency != currency {
		return nil, model.ErrInvalidCurrency
	}
	if n := c.Normalized.Number; n != nil && !signed && n.Sign() < 0 {
		return nil, model.ErrInvalidValue
	}
	return &c, nil
}

func money(a Amounts, currency model.Currency) (Money, error) {
	var out Money
	var err error
	if out.Buy, err = convert(a.Buy, currency, false); err != nil {
		return Money{}, err
	}
	if out.Sell, err = convert(a.Sell, currency, false); err != nil {
		return Money{}, err
	}
	if out.ReportedNet, err = convert(a.ReportedNet, currency, true); err != nil {
		return Money{}, err
	}
	err = out.calculate()
	return out, err
}

func (m *Money) calculate() error {
	b, s := number(m.Buy), number(m.Sell)
	if b == nil || s == nil {
		return nil
	}
	net, err := b.Sub(*s)
	if err == nil {
		m.Net = &net
	}
	return err
}
