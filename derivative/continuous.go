package derivative

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// ContinuousQuery 用同品种、同场次组的自有合约和日表构建本地主力。
// Dates 为交易日闭区间，AsOf 限制整个回放。每个交易日另有独立的决策截止时刻。
type ContinuousQuery struct {
	Venue        model.Venue
	Product      string
	SessionGroup string
	Dates        model.DateRange
	AsOf         time.Time
	Metric       MainMetric
}

// RollReason 区分可交易合约间的指标切换和旧合约退出可交易期限。
type RollReason string

const (
	// RollMetric 表示两份仍可交易的合约按上期手数排序后发生切换。
	RollMetric RollReason = "metric"
	// RollExpiry 表示旧合约已过最后交易日。
	RollExpiry RollReason = "expiry"
)

// Rollover 在 Effective 的首个场次生效。两侧均使用 Anchor 交易日同一版日表的收盘。
// Gap 为新合约减旧合约，保留符号。缺一侧时不计算。
type Rollover struct {
	Effective, Anchor model.Date
	From, To          Key
	Reason            RollReason
	OldClose          *model.Decimal
	NewClose          *model.Decimal
	Gap               *model.Decimal
}

// ContinuousDay 保留逐日映射、原始日表和从查询起点向后累加的价差调整。
// Daily 缺失时仍可有开市前确定的主力。AdjustedClose 为原收盘加 Offset。
// 选择或换月价差有缺口后，后续 Offset 与 AdjustedClose 均为空。
type ContinuousDay struct {
	MainSelection
	PriceAsOf     time.Time
	Daily         *FutureDaily
	Roll          *Rollover
	Offset        *model.Decimal
	AdjustedClose *model.Decimal
}

var (
	// ErrRollPrice 表示没有同日、同版的两侧原始收盘价。
	ErrRollPrice = fmt.Errorf("missing roll close: %w", model.ErrNotCovered)
	// ErrCloseMissing 表示指定交易日尚无可用的收盘。
	ErrCloseMissing = fmt.Errorf("daily close unavailable: %w", model.ErrNotCovered)
)

func (q ContinuousQuery) group() productKey {
	return productKey{marketKey{model.MarketCN, q.Venue, model.AssetFuture}, q.Product, q.SessionGroup}
}

func (q ContinuousQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.Dates.Validate() != nil || strings.TrimSpace(q.Product) == "" ||
		q.Metric != MainByInterest && q.Metric != MainByVolume {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !supportedFuture(q.Venue) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	scope := futureScope(q.Venue)
	scope.Dates = &q.Dates
	return scope, nil
}

func samePriceUnit(a, b *Rule) bool {
	return a.PriceUnit == b.PriceUnit && a.Currency == b.Currency
}

// 新合约在换月前日比旧合约高多少，换月以后就从原价中扣除多少。
func (d *ContinuousDay) link(prev Specification, rows map[Key]FutureDaily) error {
	old, next := rows[prev.Key], rows[d.Spec.Key]
	if prev.Key == d.Spec.Key {
		if !samePriceUnit(prev.Rule, d.Spec.Rule) {
			return model.ErrUnitMismatch
		}
		return nil
	}
	r := &Rollover{Effective: d.Date, Anchor: d.Signal.Date, From: prev.Key, To: d.Spec.Key,
		Reason: RollMetric, OldClose: old.Close, NewClose: next.Close}
	d.Roll = r
	if !prev.active(d.Date) {
		r.Reason = RollExpiry
	}
	if old.Close == nil || next.Close == nil {
		return ErrRollPrice
	}
	if !samePriceUnit(prev.Rule, old.Spec.Rule) || !samePriceUnit(old.Spec.Rule, next.Spec.Rule) || !samePriceUnit(next.Spec.Rule, d.Spec.Rule) {
		return model.ErrUnitMismatch
	}
	gap, err := next.Close.Sub(*old.Close)
	if err != nil {
		return err
	}
	r.Gap = &gap
	if d.Offset != nil {
		adjusted, err := d.Offset.Sub(gap)
		if err != nil {
			return err
		}
		d.Offset = &adjusted
	}
	return nil
}

func (b *Futures) closePrice(ctx context.Context, d *ContinuousDay, cal *calendar.Calendar) error {
	// 开市后公布的场次修订只影响收盘确认，不改变开市前选定的合约和换月依据。
	day, err := cal.Lookup(d.Date, d.PriceAsOf)
	if err != nil {
		return errors.Join(ErrCloseMissing, err)
	}
	if day.Status != calendar.Open {
		return errors.Join(ErrCloseMissing, calendar.ErrOutsideSession)
	}
	if len(day.Sessions) == 0 {
		return errors.Join(ErrCloseMissing, calendar.ErrSessions)
	}
	end := sessionEnd(day)
	if d.PriceAsOf.Before(end) {
		return ErrCloseMissing
	}
	q := DailyQuery{FutureDay: FutureDay{Venue: d.Spec.ID.Venue, Product: d.Spec.Product, Date: d.Date},
		Code: d.Spec.ID.Code, Month: d.Spec.Month, AsOf: d.PriceAsOf}
	result, err := b.Daily(ctx, q)
	if len(result.Records) == 0 {
		return errors.Join(ErrCloseMissing, err)
	}
	raw := result.Records[0].Value
	if raw.Published.At != nil && raw.Published.At.Time().Before(end) {
		return errors.Join(ErrCloseMissing, model.ErrInvalidTime)
	}
	d.Daily = &raw
	if raw.Close == nil {
		return errors.Join(ErrCloseMissing, err)
	}
	if !samePriceUnit(raw.Spec.Rule, d.Spec.Rule) {
		return model.ErrUnitMismatch
	}
	if d.Offset != nil {
		adjusted, calcErr := raw.Close.Add(*d.Offset)
		if calcErr != nil {
			return calcErr
		}
		d.AdjustedClose = &adjusted
	}
	return err
}

type tradingDay struct {
	calendar.Day
	err error
}

// 只越过明确的非交易日。缺失的日历或首场意味着链条在该日断开。
func (s *schedule) tradingDays(ctx context.Context, q ContinuousQuery) ([]tradingDay, error) {
	var days []tradingDay
	for date := q.Dates.Start; ; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d, err := s.opening(date, q.AsOf)
		if err != nil || d.Status == calendar.Open {
			d.Date = date
			days = append(days, tradingDay{d, err})
		}
		if date == q.Dates.End {
			return days, nil
		}
		date, err = date.AddDays(1)
		if err != nil {
			return nil, err
		}
	}
}

// Continuous 用开市前的已知信息选合约，用日后可见的日表单独取收盘。
// 区间内的收盘版本冻结在下一交易日开市前，尾日取 AsOf。更正不会改写过去的选择。
// 单日失败保留日期与原因，后续可恢复合约映射，但不会跨缺口接续价差调整。
func (b *Futures) Continuous(ctx context.Context, q ContinuousQuery) (model.Result[ContinuousDay], error) {
	var out model.Result[ContinuousDay]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = model.Provenance{Source: b.source, Method: model.MethodCompute, Origin: model.OriginDerived,
		Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN, Dates: &q.Dates}}
	s := b.catalog.schedules[q.group()]
	if s == nil {
		fail(&out, "future.session", calendar.ErrSessions)
		return finish(out)
	}
	days, err := s.tradingDays(ctx, q)
	if err != nil {
		return out, err
	}
	var prev *MainSelection
	offset := new(model.Decimal)
	for i, d := range days {
		if err := ctx.Err(); err != nil {
			return model.Result[ContinuousDay]{}, err
		}
		problem := func(object string, cause error) {
			fail(&out, object, cause)
			out.Failures[len(out.Failures)-1].Coverage.Dates = &model.DateRange{Start: d.Date, End: d.Date}
		}
		if d.err != nil {
			problem("future.session", d.err)
			prev, offset = nil, nil
			continue
		}
		sel, rows, err := b.selectMain(ctx, q, s.cal, d.Day)
		if err != nil {
			problem("future.main", err)
			prev, offset = nil, nil
			continue
		}
		v := ContinuousDay{MainSelection: sel, PriceAsOf: q.AsOf}
		if offset != nil {
			n := *offset
			v.Offset = &n
		}
		if prev != nil {
			if prev.Date != v.Signal.Date {
				problem("future.session", calendar.ErrConflict)
				v.Offset = nil
			} else if err := v.link(prev.Spec, rows); err != nil {
				problem("future.roll", err)
				v.Offset = nil
			}
		}
		if i+1 < len(days) && days[i+1].err == nil {
			v.PriceAsOf = days[i+1].Sessions[0].Period.Start.Add(-time.Nanosecond)
		}
		if err := b.closePrice(ctx, &v, s.cal); err != nil {
			problem("future.close", err)
		}
		prev, offset = &v.MainSelection, v.Offset
		out.Records = append(out.Records, model.Record[ContinuousDay]{Value: v})
	}
	if err := ctx.Err(); err != nil {
		return model.Result[ContinuousDay]{}, err
	}
	return finish(out)
}

var continuousEndpoint = guanchao.NewEndpoint[ContinuousQuery, ContinuousDay]("future.continuous", ContinuousQuery.describe)

// FutureContinuousEndpoint 返回本地计算的连续回放端点，不接收供应商连续代码。
func FutureContinuousEndpoint() *guanchao.Endpoint[ContinuousQuery, ContinuousDay] {
	ep := *continuousEndpoint
	return &ep
}

// RegisterContinuous 注册使用自有日表计算的主力回放。各品种仍需提供实际场次。
func (b *Futures) RegisterContinuous(client *guanchao.Client) error {
	return guanchao.Register(client, FutureContinuousEndpoint(), b.source, model.MethodCompute, b.scopes(false),
		localReader[ContinuousQuery, ContinuousDay](b.Continuous))
}
