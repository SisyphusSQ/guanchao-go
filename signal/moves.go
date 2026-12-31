// Package signal 用调用方获准的行情和披露离线复算市场信号，分列本地条件、来源标签与正式名单。
package signal

import (
	"context"
	"reflect"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// MoveStock 同时限定历史证券身份与当时使用的代码，避免同码证券串联。
type MoveStock struct {
	ID         security.ID
	Instrument model.InstrumentID
}

func (s MoveStock) valid() bool {
	i := s.Instrument
	return strings.TrimSpace(string(s.ID)) != "" && i.Validate() == nil && i.Market == model.MarketCN &&
		i.Asset == model.AssetStock && (i.Venue == model.VenueXSHG || i.Venue == model.VenueXSHE || i.Venue == model.VenueBJSE)
}

// MoveQuery 按触发日闭区间查一只股票，AsOf 独立限定当时可见的资料。
type MoveQuery struct {
	Stock MoveStock
	Dates model.DateRange
	AsOf  time.Time
}

const moveZone = "Asia/Shanghai"

func (q MoveQuery) valid() bool {
	return q.Stock.valid() && q.Dates.Validate() == nil && !q.AsOf.IsZero()
}

// MoveTrading 表示有资料支持的当日交易条件，零值为未知。
type MoveTrading string

const (
	MoveLimited   MoveTrading = "limited"   // 有价格限制的竞价交易日。
	MoveUnlimited MoveTrading = "unlimited" // 无涨跌幅限制，不计入指标。
	MoveHalted    MoveTrading = "halted"    // 全天停牌，不推测跨停牌的衔接方式。
)

// MoveBasis 是一份同日输入快照的依据。Origin 的公布时间应覆盖所用材料中最晚一项。
// NormalSince、SevereSince 分别是有证据确认至当日连续可计算、其间无须重算的首日。
// 须按交易所公布及复牌情况提供，不能以本地命中代替。零值表示没有这项依据。
type MoveBasis struct {
	Origin                    content.Origin
	Board                     MoveBoard
	Trading                   MoveTrading
	NormalSince               model.Date     `json:",omitempty"`
	SevereSince               model.Date     `json:",omitempty"`
	Previous                  *model.Decimal // 交易所可比前收盘价，人民币元/股。
	ExRight                   bool           // 当日因除权除息使用调整后的前收盘价。
	Benchmark                 string
	IndexPrevious, IndexClose *model.Decimal // 同期基准前收与收盘点数。
}

// MoveDay 将一只股票的当日条件与未复权日线绑定。不同版本先由调用方按截止点选定。
type MoveDay struct {
	StockID security.ID
	Bar     stock.DailyBar
	Basis   MoveBasis
}

// MoveSeries 是获准的本地复算输入。Days 可包含预热日及其他证券。
type MoveSeries struct {
	Calendar *calendar.Calendar
	History  *security.History
	Days     []MoveDay
}

// MoveSample 只保存已可见的输入。Close 为元/股，Turnover 为小数比率。
// Gap 给出无法参与整日计算的原因，单一指标缺值由对应明细说明。
type MoveSample struct {
	Day             model.Date
	CalendarVersion string
	Basis           *MoveBasis
	Listing         *security.Period[security.Listing]
	Risk            *security.Period[security.Risk]
	Close, Turnover *model.Decimal
	Gap             string
}

// MoveStatus 是一条本地条件的核对结果。
type MoveStatus string

const (
	MoveHit      MoveStatus = "hit"      // 存在满足条件的可复核窗口。
	MoveMiss     MoveStatus = "miss"     // 所需窗口完整，未达阈值。
	MoveUnknown  MoveStatus = "unknown"  // 缺少必要依据。
	MoveExcluded MoveStatus = "excluded" // 已明确不参与该日计算。
)

// MoveDetail 按触发交易日、规则各保留一条。规则无法确定时 Rule 为空。
// Inputs 按时间升序，含换手率的前五日。Window 只指判定期，不含比较期。
// 数值为展示用的偏离百分点、换手倍数及累计换手百分值，比较时不舍入。
type MoveDetail struct {
	Day                                  model.Date
	Rule                                 *MoveRule
	Status                               MoveStatus
	Reason                               string
	Window                               *model.DateRange
	Inputs                               []MoveSample
	Deviation, Multiple, TurnoverPercent *model.Decimal
}

// MoveCount 将已确认的事件数与缺口分开。Rows 是对应明细的零基下标。
// 仅当没有未知项时 Total 才为完整计数，不能将有缺口的空结果当成零次。
type MoveCount struct {
	Confirmed int
	Rows      []int
	Unknown   int
	Total     *int
}

func (c *MoveCount) finish() {
	c.Confirmed = len(c.Rows)
	if c.Unknown == 0 {
		n := c.Confirmed
		c.Total = &n
	}
}

// MoveReport 是本地条件结果。Count 只统计命中，不能用作正式监管事件数。
type MoveReport struct {
	Query                         MoveQuery
	CalendarSource, HistorySource string
	Details                       []MoveDetail
	Count                         MoveCount
}

// Evaluate 在指定的日历和历史状态上独立计算每个交易日，保留预热不足及缺数行。
// 日历未知日会显式中断窗口，已确认休市日不占交易日。输入记录冲突时不择一使用。
func (s MoveSeries) Evaluate(ctx context.Context, q MoveQuery) (MoveReport, error) {
	if !q.valid() || s.Calendar == nil || s.History == nil {
		return MoveReport{}, model.ErrInvalidRequest
	}
	info := s.Calendar.Info()
	id := q.Stock.Instrument
	if info.Market != id.Market || info.Venue != id.Venue || info.Zone != moveZone {
		return MoveReport{}, model.ErrInvalidRequest
	}
	start := q.Dates.Start
	// 最大三十个交易日，额外一日用于核对最早起点的前收，缺失时保留已明示的前收。
	for i := 0; i < 30; i++ {
		prev, err := s.Calendar.Previous(start, false, q.AsOf)
		if err != nil {
			break
		}
		start = prev.Date
	}
	rows, err := s.visible(ctx, q, start)
	if err != nil {
		return MoveReport{}, err
	}
	out := MoveReport{Query: q, CalendarSource: info.Source}
	var samples []MoveSample
	for date := start; ; date, _ = date.AddDays(1) {
		if err := ctx.Err(); err != nil {
			return MoveReport{}, err
		}
		d, err := s.Calendar.Lookup(date, q.AsOf)
		if err != nil || d.Status == calendar.Open {
			sample := MoveSample{Day: date, Gap: "交易日历未确认"}
			if err == nil {
				sample, out.HistorySource = s.sample(ctx, q, d, rows[date])
			}
			samples = append(samples, sample)
			if date >= q.Dates.Start {
				out.evaluateDay(id.Venue, samples)
			}
		}
		if date == q.Dates.End {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return MoveReport{}, err
	}
	out.Count.finish()
	return out, nil
}

func (s MoveSeries) visible(ctx context.Context, q MoveQuery, start model.Date) (map[model.Date]MoveDay, error) {
	rows := make(map[model.Date]MoveDay)
	uncertain := make(map[model.Date]bool)
	for _, row := range s.Days {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if row.StockID != q.Stock.ID || row.Bar.ID != q.Stock.Instrument {
			continue
		}
		day, origin := row.Bar.Date, row.Basis.Origin
		if day.Validate() != nil {
			return nil, model.ErrData
		}
		if day < start || day > q.Dates.End {
			continue
		}
		known, err := origin.VisibleAt(q.AsOf)
		if err != nil {
			uncertain[day] = true
			continue
		}
		if !known {
			continue
		}
		published, err := origin.Published.DatesIn(moveZone)
		if origin.Validate() != nil || err != nil || published.End < day {
			return nil, model.ErrData
		}
		if other, ok := rows[day]; ok && !reflect.DeepEqual(other, row) {
			return nil, model.NewError(model.ErrData, stock.ErrConflict)
		}
		rows[day] = row
	}
	for day := range uncertain {
		delete(rows, day)
	}
	return rows, nil
}

func (s MoveSeries) sample(ctx context.Context, q MoveQuery, day calendar.Day, row MoveDay) (MoveSample, string) {
	i := q.Stock.Instrument
	h, _ := s.History.Lookup(ctx, security.HistoryQuery{
		ID: q.Stock.ID, Scope: security.Scope{Market: i.Market, Venue: i.Venue, Asset: i.Asset}, Day: day.Date, AsOf: q.AsOf,
	})
	point := MoveSample{Day: day.Date, CalendarVersion: day.Version}
	// 名称缺失并不妨碍判断上市与风险状态，两项分别查证。
	if len(h.Records) > 0 {
		state := h.Records[0].Value
		point.Listing, point.Risk = state.Listing, state.Risk
	}
	if row.Bar.Date != "" {
		b := row.Basis
		b.Origin = b.Origin.Clone()
		b.Previous = moveNumber(b.Previous)
		b.IndexPrevious = moveNumber(b.IndexPrevious)
		b.IndexClose = moveNumber(b.IndexClose)
		point.Basis = &b
	}
	switch {
	case point.Listing == nil || point.Risk == nil:
		point.Gap = "上市或风险状态未确认"
	case point.Basis == nil:
		point.Gap = "缺少截至查询时可见的行情及交易条件"
	case row.Basis.Trading != MoveLimited:
		point.Gap = "未确认有涨跌幅限制的竞价交易"
	case row.Bar.Basis != stock.Unadjusted || row.Bar.Status != stock.Final:
		point.Gap = "缺少定稿的未复权日线"
	default:
		v := row.Bar.Close.Normalized
		if v.Unit == model.UnitCurrency && v.Currency == model.CurrencyCNY && v.Validate() == nil {
			point.Close = moveNumber(v.Number)
		}
		if row.Bar.Turnover != nil {
			r := row.Bar.Turnover.Normalized
			if r.Unit == model.UnitRatio && r.Validate() == nil {
				point.Turnover = moveNumber(r.Number)
			}
		}
	}
	return point, h.Meta.Source
}

func moveNumber(v *model.Decimal) *model.Decimal {
	if v == nil {
		return nil
	}
	n := *v
	return &n
}
