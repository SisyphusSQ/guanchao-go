package signal

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// LimitInput 是单一证券单个交易日的同版资料。Daily 与 FinalClose 二选一。
// Base 是当日适用的前收或除权参考价，不自动取上一行收盘。Quote 仅提供实报限价和参考价。
// 需要盘中路径时，同时提供全天逐笔 Trades、独立口径 Terms 及可比的定稿 Daily。
type LimitInput struct {
	ID         model.InstrumentID
	Date       model.Date
	Evidence   LimitEvidence
	Profile    LimitProfile
	Trading    security.TradingStatus
	Base       *model.Value
	Quote      *stock.Quote
	Daily      *stock.DailyResult
	FinalClose *model.Value
	Trades     *stock.TradeResult
	Terms      *stock.TradeDayTerms
}

// LimitQuery 在一个场所的固定名单上按开市日复算。Rules 为空时没有默认规则。
type LimitQuery struct {
	Calendar *calendar.Calendar
	Dates    model.DateRange
	AsOf     time.Time
	IDs      []model.InstrumentID
	Policy   LimitHaltPolicy
	Rules    []LimitRule
	Inputs   []LimitInput
}

// LimitStatus 区分有上下限、明确不设限、停牌、非上市交易阶段与资料不足。
type LimitStatus string

const (
	LimitKnown        LimitStatus = "limited"
	LimitUnrestricted LimitStatus = "unrestricted"
	LimitHalted       LimitStatus = "halted"
	LimitInactive     LimitStatus = "inactive"
	LimitUnknown      LimitStatus = "unknown"
)

// LimitSide 保留实报、计算和最终采用的价位。结论为空表示这一项没有证据。
// Failed 仅表示触及但没有收在限制价，Flat 表示当日成交价格全在该档。
type LimitSide struct {
	Reported, Calculated, Price    *model.Decimal
	Origin                         model.Origin
	AtClose, Touched, Failed, Flat *bool
	Streak                         *Streak
	Path                           *LimitPath
}

// LimitDay 记录输入及逐日推导。金额以每股货币主单位表示。定稿收盘片段缺少高低价时只判收盘。
// 逐笔核对失败仍保留独立日线结论，具体缺口由 Result.Failures 指明。
type LimitDay struct {
	ID                           model.InstrumentID
	Date                         model.Date
	Trading                      security.TradingStatus
	Profile                      LimitProfile
	Evidence                     *LimitEvidence
	Rule                         *LimitRule
	Status                       LimitStatus
	QuoteSource, DailySource     *model.Provenance
	QuoteVersion, DailyVersion   string
	Currency                     model.Currency
	Base, Open, High, Low, Close *model.Decimal
	Upper, Lower                 LimitSide
	Comparison                   *stock.TradeDayComparison
}

// LimitResult 按开市日升序、名单原顺序给出明细。Stats 与 Calendar.Records 对齐。
type LimitResult struct {
	AsOf     time.Time
	Policy   LimitHaltPolicy
	Calendar model.Result[calendar.Day]
	Result   model.Result[LimitDay]
	Stats    []LimitStats
}

type limitKey struct {
	id  model.InstrumentID
	day model.Date
}

func (q LimitQuery) index(days []model.Record[calendar.Day]) (map[limitKey]LimitInput, limitRules, error) {
	info := q.Calendar.Info()
	if info.Market != model.MarketCN || info.Zone != "Asia/Shanghai" ||
		info.Venue != model.VenueXSHE && info.Venue != model.VenueXSHG && info.Venue != model.VenueBJSE {
		return nil, nil, model.ErrUnsupported
	}
	ids := make(map[model.InstrumentID]bool, len(q.IDs))
	for _, id := range q.IDs {
		if id.Validate() != nil || id.Market != info.Market || id.Venue != info.Venue || id.Asset != model.AssetStock || ids[id] {
			return nil, nil, model.ErrInvalidRequest
		}
		ids[id] = true
	}
	open := make(map[model.Date]bool, len(days))
	for _, d := range days {
		open[d.Value.Date] = true
	}
	inputs := make(map[limitKey]LimitInput, len(q.Inputs))
	for _, day := range q.Inputs {
		k := limitKey{day.ID, day.Date}
		if _, found := inputs[k]; found || !open[k.day] || !ids[k.id] {
			return nil, nil, model.ErrInvalidRequest
		}
		inputs[k] = day
	}
	rules := limitRules{}
	for _, r := range q.Rules {
		if r.Venue != info.Venue {
			continue
		}
		if err := r.validate(); err != nil {
			return nil, nil, err
		}
		rules[r.Profile] = append(rules[r.Profile], r)
	}
	return inputs, rules, nil
}

// AnalyzeLimits 本地核对指定名单在各开市日的收盘、逐笔路径、连续计数和昨日涨停池。
// 日历缺日时无法确定相邻交易日，整次停止。个股缺报仅影响关联的明细和分母。
func AnalyzeLimits(ctx context.Context, q LimitQuery) (LimitResult, error) {
	out := LimitResult{AsOf: q.AsOf, Policy: q.Policy}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	through, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	if err != nil || q.AsOf.IsZero() || q.Dates.End > through || q.Calendar == nil || len(q.IDs) == 0 ||
		q.Policy != LimitHaltBreak && q.Policy != LimitHaltSkip {
		return out, model.ErrInvalidRequest
	}
	out.Calendar, err = q.Calendar.TradingDays(ctx, q.Dates, q.AsOf)
	if err != nil {
		return out, err
	}
	inputs, rules, err := q.index(out.Calendar.Records)
	if err != nil {
		return out, err
	}
	r := &out.Result
	r.Meta = model.Provenance{Source: "price-limits", Method: model.MethodCompute, Origin: model.OriginDerived, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &q.Dates}}
	r.Completeness = model.Complete
	streaks := make([]streakPair, len(q.IDs))
	var previous []model.Record[LimitDay]
	for _, session := range out.Calendar.Records {
		start := len(r.Records)
		for i, id := range q.IDs {
			if err := ctx.Err(); err != nil {
				return LimitResult{}, err
			}
			date := session.Value.Date
			d := LimitDay{ID: id, Date: date, Status: LimitUnknown, Trading: security.TradingUnknown}
			in, found := inputs[limitKey{id, date}]
			var problem error
			if !found {
				problem = model.ErrNotCovered
			} else {
				problem = d.evaluate(ctx, in, rules, q.AsOf)
			}
			if problem != nil {
				if err := ctx.Err(); err != nil {
					return LimitResult{}, err
				}
				object, kind := "limit.day", model.ErrData
				if errors.Is(problem, ErrLimitPath) {
					object = "limit.path"
				}
				if errors.Is(problem, model.ErrNotCovered) || errors.Is(problem, model.ErrTimeUncertain) {
					kind = model.ErrNotCovered
				}
				r.Failures = append(r.Failures, model.Failure{Instrument: &id, Object: object,
					Coverage: model.Coverage{Market: id.Market, Dates: &model.DateRange{Start: date, End: date}},
					Err:      model.NewError(kind, problem)})
				r.Completeness = model.Partial
			}
			streaks[i].apply(&d, q.Policy)
			r.Records = append(r.Records, model.Record[LimitDay]{Value: d})
		}
		current := r.Records[start:]
		out.Stats = append(out.Stats, limitStats(current, previous))
		previous = current
	}
	return out, r.Err()
}

func (d *LimitDay) evaluate(ctx context.Context, in LimitInput, rules limitRules, asOf time.Time) error {
	visible, err := in.Evidence.visible(asOf)
	if err != nil {
		return err
	}
	if !visible {
		return model.ErrNotCovered
	}
	// 结果只保留所需依据，不通过字段指针长期引用整份逐笔输入。
	evidence := in.Evidence
	d.Evidence, d.Profile, d.Trading = &evidence, in.Profile, in.Trading
	switch d.Trading {
	case security.Halted, security.ListingInactive:
		if in.Daily != nil || in.FinalClose != nil || in.Trades != nil || in.Terms != nil {
			return model.ErrData
		}
		d.Status = LimitHalted
		if d.Trading == security.ListingInactive {
			d.Status = LimitInactive
		}
		return nil
	case security.NoHalt, security.IntradayHalt, security.Resumed, security.TradingUnknown:
		// 可独立确认发生过交易而无停复牌公告。只采信实成交日的定稿价，
		// 不将成交或缺报解释为全天正常交易或停牌。
	default:
		return model.ErrNotCovered
	}
	published, err := in.Evidence.Published.DatesIn("Asia/Shanghai")
	if err != nil || published.Start < in.Date {
		return model.ErrInvalidTime
	}
	if err = d.observations(in, asOf); err != nil {
		return err
	}
	d.Rule, err = rules.find(d.Profile, d.Date, asOf)
	if err != nil {
		return err
	}
	if err = d.classify(); err != nil {
		return err
	}
	if d.Status == LimitKnown && (in.Trades != nil || in.Terms != nil) {
		if err = d.path(ctx, in, asOf); err != nil {
			return errors.Join(ErrLimitPath, err)
		}
	}
	return nil
}
