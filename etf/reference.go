package etf

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Reference 按业务日查询截至 AsOf 可见的每份 IOPV。At 必须是估值基准时刻。
// 结果可单独核对历史原报，不说明当前仍新鲜。盘中比较请另设 PremiumQuery.FreshSince。
func (b *Book) Reference(ctx context.Context, q Query) (model.Result[IOPV], error) {
	if !q.valid() {
		return model.Result[IOPV]{}, model.ErrInvalidRequest
	}
	return query(ctx, b, q, b.references, "etf.iopv", checkedReference)
}

func checkedReference(v IOPV, c model.Currency) (IOPV, Issue) {
	v.Stamp = v.Stamp.clone()
	v.Value = cloneValue(v.Value)
	if !positive(&v.Value) {
		return v, InvalidReference
	}
	if v.Value.Normalized.Currency != c {
		return v, DifferentCurrency
	}
	return v, ""
}

var referenceEndpoint = guanchao.NewEndpoint[Query, IOPV]("etf.iopv", func(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.Instrument.Venue, Snapshot, &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}), nil
})

// ReferenceEndpoint 返回自备且已获权的 ETF 参考净值查询端点。
func ReferenceEndpoint() *guanchao.Endpoint[Query, IOPV] { ep := *referenceEndpoint; return &ep }

// RegisterReference 仅为本机注册自备 IOPV。
func (b *Book) RegisterReference(c *guanchao.Client) error {
	return b.RegisterReferenceFor(c, guanchao.Local)
}

// RegisterReferenceFor 按已获准用途注册资料中确有 IOPV 的场所，不授予行情账户权限。
func (b *Book) RegisterReferenceFor(c *guanchao.Client, env guanchao.Environment) error {
	s := b.references.scopes(Snapshot)
	if len(s) == 0 {
		return model.ErrUnsupported
	}
	return guanchao.RegisterFor(c, referenceEndpoint, b.source, model.MethodCustom, s, provider[Query, IOPV](b.Reference), env)
}

// ObservationGap 返回报价观察时刻减去 IOPV 估值时刻。负数表示估值晚于报价。
// 日线或缺任一时点时第二个返回值为 false。存在时间差不保证可比。
func (p Premium) ObservationGap() (time.Duration, bool) {
	if p.Basis != PriceToIOPV || p.Quote == nil || p.Quote.At == nil || p.IOPV == nil || p.IOPV.At == nil {
		return 0, false
	}
	return p.Quote.At.Time().Sub(p.IOPV.At.Time()), true
}

// ReportedPremium 保存独立原报。盘中基准下 Stamp.At 是报价时刻，ValuedAt 是
// IOPV 的估值时刻。正式日线的两项时刻留空。Ratio 按溢价为正，可用比例、百分数或基点。
type ReportedPremium struct {
	Stamp
	Basis    Basis
	ValuedAt *model.Instant
	Currency model.Currency
	Ratio    model.Value
	Received model.Instant
}

// Difference 核对基准、份额、币种和时点后，返回复算比率减原报比率，以小数表示。
// 不反推缺失的基准值，不将来源的四舍五入误差抹平。
func (p Premium) Difference(r ReportedPremium) (model.Decimal, error) {
	var zero model.Decimal
	if p.Ratio == nil || p.Quote == nil {
		return zero, model.ErrNotCovered
	}
	if p.Listing != r.Listing {
		return zero, WrongListing
	}
	if p.PriceDay != r.Day || p.ReferenceDay != r.Day {
		return zero, DifferentDay
	}
	if p.Basis != r.Basis || p.Basis != PriceToIOPV && p.Basis != CloseToNAV {
		return zero, model.ErrInvalidRequest
	}
	if r.Currency != p.Quote.Price.Normalized.Currency {
		return zero, DifferentCurrency
	}
	if p.Basis == PriceToIOPV {
		if _, ok := p.ObservationGap(); !ok || r.At == nil || r.ValuedAt == nil || !r.At.Time().Equal(p.Quote.At.Time()) || !r.ValuedAt.Time().Equal(p.IOPV.At.Time()) {
			return zero, model.ErrTimeUncertain
		}
	} else if r.ValuedAt != nil {
		return zero, model.ErrInvalidRequest
	}
	if !r.Stamp.valid(p.Basis == PriceToIOPV) || r.Received.String() == "" {
		return zero, model.ErrInvalidRequest
	}
	if r.Received.Time().After(p.AsOf) {
		return zero, NotReceived
	}
	visible, err := r.Published.VisibleAt(p.AsOf)
	if err != nil {
		return zero, err
	}
	if !visible {
		return zero, Unpublished
	}
	if known, err := r.Published.VisibleAt(r.Received.Time()); !known && err == nil {
		return zero, model.ErrInvalidTime
	}
	// 不能拿后来更正的价格或估值核对较早的原报。日期级证据发生重叠时保留未决。
	var ref model.Publication
	if p.Basis == PriceToIOPV {
		ref = p.IOPV.Published
	} else if p.NAV != nil {
		ref = p.NAV.Published
	} else {
		return zero, model.ErrNotCovered
	}
	for _, input := range []model.Publication{p.Quote.Published, ref} {
		if input.At != nil && input.SameEvidence(r.Published) {
			continue
		}
		latest, err := model.LatestPublished([]model.VersionTimes{{Published: input}, {Published: r.Published}})
		if err != nil {
			return zero, err
		}
		if latest != 1 {
			return zero, model.ErrVersionConflict
		}
	}
	ratio, err := r.Ratio.Convert(model.UnitRatio, nil)
	if err != nil {
		return zero, err
	}
	if ratio.Normalized.Number == nil {
		return zero, model.ErrNotCovered
	}
	return p.Ratio.Sub(*ratio.Normalized.Number)
}
