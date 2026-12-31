package signal

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// BreadthBasis 是一只证券当日的限价依据。Evidence 必须覆盖实际板块、阶段、风险、
// 交易状态和该版行情的未复权口径。Base 是当日适用参考价，不自动取行情昨收。
// Final 可附独立核实的同日定稿日线，另需提供对应场所的交易日历。
type BreadthBasis struct {
	ID           model.InstrumentID
	Day          model.Date
	QuoteVersion string
	Evidence     LimitEvidence
	Profile      LimitProfile
	Trading      security.TradingStatus
	Base         *model.Value
	Final        *stock.DailyResult
}

// BreadthQuery 在同一观察截止点核对三地实际截面，不发网络请求。
// PercentCuts 是可选的严格递增百分数边界，10 表示 10%。规则不自动选择。
type BreadthQuery struct {
	Snapshot    stock.ReportedSnapshot
	AsOf        time.Time
	PercentCuts []model.Decimal
	Bases       []BreadthBasis
	Rules       []LimitRule
	Calendars   map[model.Venue]*calendar.Calendar
}

// BreadthState 为一只证券的互斥统计分类。
type BreadthState string

const (
	BreadthUp      BreadthState = "up"       // 最新点高于正昨收。
	BreadthDown    BreadthState = "down"     // 最新点低于正昨收。
	BreadthFlat    BreadthState = "flat"     // 有成交且与正昨收相同。
	BreadthNoBase  BreadthState = "no_base"  // 有现价及成交，缺可比昨收。
	BreadthHalted  BreadthState = "halted"   // 名单时刻证实停牌，含临时停牌。
	BreadthNoTrade BreadthState = "no_trade" // 同日零成交，未据此推断停牌。
	BreadthMissing BreadthState = "missing"  // 缺报、过期、不可用或矛盾。
)

// LimitObservation 区分报价时在限价、截至报价时触及和定稿收盘在限价。
// nil 表示无法核实。所有判断只按成交价格，不能证明委托簿锁定。
type LimitObservation struct {
	Reported, Calculated, Price *model.Decimal
	Origin                      model.Origin
	Current, Touched, AtClose   *bool
}

// BreadthStock 保留股票池状态、实际报价和限价证据。LimitUnknown 不影响独立的涨跌判断。
type BreadthStock struct {
	ID                  model.InstrumentID
	Board               string
	Listing             security.Listing
	Market              calendar.Status
	Trading             security.TradingStatus
	Risk                security.Risk
	State               BreadthState
	Last, PreviousClose *model.Decimal
	Currency            model.Currency
	QuoteVersion        string
	At, Received        *model.Instant
	Limit               LimitStatus
	Base                *model.Decimal
	Rule                *LimitRule
	Evidence            *LimitEvidence
	Upper, Lower        LimitObservation
	FinalSource         *model.Provenance
	FinalVersion        string
}

// BreadthCounts 的 Expected 是七个互斥状态的和。Buckets 只分配上涨、下跌和平盘，
// 区间左闭右开，两端无界。限价与收盘计数另有分母，不将缺少证据的证券算作否。
type BreadthCounts struct {
	Expected, Up, Down, Flat, NoBase, Halted, NoTrade, Missing int
	Buckets                                                    []int
	Limited, Unrestricted, LimitUnknown                        int
	UpperObserved, LowerObserved                               int
	AtUpper, AtLower, TouchedUpper, TouchedLower               int
	FinalCount, ClosedUpper, ClosedLower                       int
}

// VenueBreadth 只统计该场所的在市名单。DenominatorKnown 不证明时点同步。
type VenueBreadth struct {
	Venue                          model.Venue
	DenominatorKnown, WithinWindow bool
	BreadthCounts
}

// MarketBreadth 按快照名单顺序保留每只证券及各场所统计，保留原报价来源与观察窗口。
type MarketBreadth struct {
	Source                         string
	Method                         model.Method
	Day                            model.Date
	AsOf, MembershipAt             time.Time
	MaxAge, MaxSpan                time.Duration
	PercentCuts                    []model.Decimal
	DenominatorKnown, WithinWindow bool
	BreadthCounts
	Venues []VenueBreadth
	Result model.Result[BreadthStock]
}

// AnalyzeBreadth 承接 QueryReportedSnapshot 的名单、原报和采集限制。
// 有缺口时仍可读取已核项，必须同时检查返回错误和每个场所的分母及时间标志。
func AnalyzeBreadth(ctx context.Context, q BreadthQuery) (MarketBreadth, error) {
	var empty MarketBreadth
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	s := &q.Snapshot
	day, err := model.DateAt(s.MembershipAt, "Asia/Shanghai")
	if err != nil || day != s.Day || s.MembershipAt.IsZero() || q.AsOf.Before(s.MembershipAt) || s.MaxAge < 0 || s.MaxSpan < 0 || s.Expected != len(s.Batch.Items) || len(s.Venues) != 3 {
		return empty, model.ErrInvalidRequest
	}
	for i := 1; i < len(q.PercentCuts); i++ {
		if q.PercentCuts[i-1].Cmp(q.PercentCuts[i]) >= 0 {
			return empty, model.ErrInvalidRequest
		}
	}
	bases := map[model.InstrumentID]BreadthBasis{}
	for _, b := range q.Bases {
		if _, ok := bases[b.ID]; ok || b.Day != day {
			return empty, model.ErrInvalidRequest
		}
		bases[b.ID] = b
	}
	rules := map[model.Venue]limitRules{}
	for _, r := range q.Rules {
		if err := r.validate(); err != nil {
			return empty, err
		}
		if rules[r.Venue] == nil {
			rules[r.Venue] = limitRules{}
		}
		rules[r.Venue][r.Profile] = append(rules[r.Venue][r.Profile], r)
	}
	out := MarketBreadth{Source: s.Batch.Source, Method: s.Batch.Method, Day: day, AsOf: q.AsOf, MembershipAt: s.MembershipAt, MaxAge: s.MaxAge, MaxSpan: s.MaxSpan, PercentCuts: slices.Clone(q.PercentCuts), DenominatorKnown: s.DenominatorKnown, WithinWindow: s.WithinWindow}
	result := &out.Result
	cov := model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}}
	result.Meta = model.Provenance{Source: "market-breadth", Method: model.MethodCompute, Origin: model.OriginDerived, Precision: model.PrecisionUnknown, Coverage: cov}
	fail := func(id *model.InstrumentID, field string, err error) {
		kind := model.ErrNotCovered
		if errors.Is(err, model.ErrInvalidResult) || errors.Is(err, model.ErrData) || errors.Is(err, model.ErrInvalidTime) || errors.Is(err, model.ErrInvalidCurrency) {
			kind = model.ErrData
		}
		result.Failures = append(result.Failures, model.Failure{Object: field, Instrument: id, Coverage: cov, Err: model.NewError(kind, err)})
	}
	if !s.DenominatorKnown || s.Completeness != model.Complete || s.ExceedsSpan {
		fail(nil, "snapshot", model.ErrNotCovered)
	}
	// 整批限流、拒权或截断可能与全数返回的单券记录并存。
	// Chunks.Err 含批次原始错误，跨序列化边界后仍可读取公开失败项。
	for i, ch := range s.Batch.Chunks {
		if ch.Err != nil {
			fail(nil, "batch."+strconv.Itoa(i+1), ch.Err)
		} else {
			result.Failures = append(result.Failures, ch.Failures...)
		}
		if ch.Err != nil || len(ch.Failures) > 0 {
			out.WithinWindow = false
		}
	}
	if len(q.PercentCuts) > 0 {
		out.Buckets = make([]int, len(q.PercentCuts)+1)
	}
	venues := []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE}
	for i, m := range s.Venues {
		if m.Venue != venues[i] || m.First != out.Expected || m.Expected < 0 || m.Expected > s.Expected-m.First {
			return empty, model.ErrInvalidResult
		}
		v := VenueBreadth{Venue: m.Venue, DenominatorKnown: m.DenominatorKnown, WithinWindow: m.WithinWindow}
		if out.Buckets != nil {
			v.Buckets = make([]int, len(out.Buckets))
		}
		members, err := breadthMembers(m, day)
		if err != nil {
			return empty, err
		}
		if m.PoolErr != nil || !m.DenominatorKnown {
			out.DenominatorKnown = false
			fail(nil, string(m.Venue)+".pool", m.PoolErr)
		}
		for _, item := range s.Batch.Items[m.First : m.First+m.Expected] {
			if err := ctx.Err(); err != nil {
				return empty, err
			}
			member, ok := members[item.ID]
			if !ok {
				return empty, model.ErrInvalidResult
			}
			delete(members, item.ID)
			b := bases[item.ID]
			delete(bases, item.ID)
			row := BreadthStock{ID: item.ID, Board: member.Board, Listing: member.Listing, Market: member.Market, Trading: member.Trading, Risk: member.Risk, State: BreadthMissing, Limit: LimitUnknown}
			issue := row.observe(q, item)
			if issue != nil {
				fail(&row.ID, "quote", issue)
				v.WithinWindow = false
			}
			if row.State != BreadthMissing && row.State != BreadthHalted && row.State != BreadthNoTrade {
				if err := row.limits(q, b, item.Quote, rules[m.Venue]); err != nil {
					fail(&row.ID, "limit", err)
				}
			}
			if item.Err != nil {
				fail(&row.ID, "source", item.Err)
			}
			v.add(row, q.PercentCuts)
			out.add(row, q.PercentCuts)
			result.Records = append(result.Records, model.Record[BreadthStock]{Value: row})
		}
		out.WithinWindow = out.WithinWindow && v.WithinWindow
		out.Venues = append(out.Venues, v)
	}
	if out.Expected != s.Expected || len(bases) > 0 {
		return empty, model.ErrInvalidRequest
	}
	result.Completeness = model.Complete
	if len(result.Failures) > 0 {
		result.Completeness = model.Partial
	}
	return out, result.Err()
}

func breadthMembers(m stock.ReportedVenue, day model.Date) (map[model.InstrumentID]security.Member, error) {
	out := map[model.InstrumentID]security.Member{}
	if m.Universe != nil {
		if err := m.Universe.Validate(); err != nil {
			return nil, err
		}
		for _, rec := range m.Universe.Records {
			v := rec.Value
			if v.Listed.Status != security.Included || v.Instrument == nil {
				continue
			}
			id := *v.Instrument
			if v.Day != day || id.Venue != m.Venue || id.Asset != model.AssetStock || id.Market != model.MarketCN {
				return nil, model.ErrInvalidResult
			}
			if _, ok := out[id]; ok {
				return nil, guanchao.ErrKeyConflict
			}
			out[id] = v
		}
	} else if m.DenominatorKnown {
		return nil, model.ErrInvalidResult
	}
	if len(out) != m.Expected {
		return nil, model.ErrInvalidResult
	}
	return out, nil
}
