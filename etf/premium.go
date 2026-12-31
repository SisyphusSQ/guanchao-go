package etf

import (
	"context"
	"errors"
	"math/big"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Basis 指明折溢价的实际分母。两类结果都不证明行情是实时数据。
type Basis string

const (
	CloseToNAV  Basis = "close_to_nav"
	PriceToIOPV Basis = "price_to_iopv"
)

// PremiumQuery 指明两个输入日、截止时刻和唯一基准。正式净值须来自绑定同一基金目录的 NAV。
// 比较盘中价格和 IOPV 时，FreshSince 是调用方明确的最早可接受观察时刻。
type PremiumQuery struct {
	Listing
	Basis                  Basis
	PriceDay, ReferenceDay model.Date
	AsOf                   time.Time
	FreshSince             time.Time
	NAV                    *fund.NAV
}

func (q PremiumQuery) valid() bool {
	if !q.Listing.valid() || q.AsOf.IsZero() || q.PriceDay.Validate() != nil || q.ReferenceDay.Validate() != nil {
		return false
	}
	switch q.Basis {
	case CloseToNAV:
		return q.NAV != nil
	case PriceToIOPV:
		return !q.FreshSince.IsZero() && !q.FreshSince.After(q.AsOf)
	default:
		return false
	}
}

// Premium 保留已知的原始两侧、两套日期和实际使用的时间窗口。
// Ratio 是小数比率，正为溢价、负为折价，不可比时为 nil。
type Premium struct {
	Listing
	Basis                  Basis
	PriceDay, ReferenceDay model.Date
	AsOf                   time.Time
	FreshSince             *time.Time
	Quote                  *Quote
	IOPV                   *IOPV
	NAV                    *fund.NAVRecord
	NAVSource              string
	Ratio                  *model.Decimal
}

func (v *Premium) netAsset(ctx context.Context, n *fund.NAV) error {
	r, err := n.Lookup(ctx, fund.NAVQuery{Key: v.Key, Days: []model.Date{v.ReferenceDay}, AsOf: v.AsOf})
	if len(r.Records) == 0 {
		return err
	}
	v.NAVSource = r.Meta.Source
	v.NAV = &r.Records[0].Value
	if err != nil || v.NAV.Values == nil || v.NAV.Values.Unit == nil || v.NAV.Values.Unit.Sign() <= 0 {
		return errors.Join(InvalidReference, err)
	}
	return nil
}

func (v *Premium) indicative(ctx context.Context, b *Book, currency model.Currency) error {
	ref, _, err := b.references.get(v.Listing, v.ReferenceDay, v.AsOf)
	if err != nil {
		return err
	}
	// 同日复用报价日已核实的映射。跨日只能保留参考日独立核实的原报。
	if v.ReferenceDay != v.PriceDay {
		currency, err = b.currency(ctx, v.Listing, v.ReferenceDay, v.AsOf)
		if err != nil {
			return err
		}
	}
	item, issue := checkedReference(ref, currency)
	v.IOPV = &item
	if issue != "" {
		return issue
	}
	return nil
}

func (v *Premium) calculate() error {
	var base *model.Decimal
	if v.Basis == PriceToIOPV {
		priceAt, refAt := v.Quote.At.Time(), v.IOPV.At.Time()
		day, err := model.DateAt(v.AsOf, "Asia/Shanghai")
		if err != nil || day != v.PriceDay || priceAt.Before(*v.FreshSince) || refAt.Before(*v.FreshSince) || refAt.After(priceAt) {
			return Stale
		}
		base = v.IOPV.Value.Normalized.Number
	} else {
		if v.NAV.Currency != v.Quote.Price.Normalized.Currency {
			return DifferentCurrency
		}
		base = v.NAV.Values.Unit
	}
	// 两侧已各自核对为同币种、同一份额的正数。只在最终展示时舍入。
	ratio := new(big.Rat).Quo(v.Quote.Price.Normalized.Number.Rat(), base.Rat())
	ratio.Sub(ratio, big.NewRat(1, 1))
	out, err := model.FromRat(ratio, 12, model.RoundHalfEven)
	if err != nil {
		return model.NewError(model.ErrData, err)
	}
	v.Ratio = &out
	return nil
}

// Premium 复算指定基准的折溢价。收盘比较不要求日线有完整量额，但必须有已定稿原价。
// 只要可取到至少一侧就保留资料，错日、过期或缺数时报告原因并留空比率。
func (b *Book) Premium(ctx context.Context, q PremiumQuery) (model.Result[Premium], error) {
	if !q.valid() {
		return model.Result[Premium]{}, model.ErrInvalidRequest
	}
	kind := Snapshot
	if q.Basis == CloseToNAV {
		if !q.NAV.UsesDirectory(b.directory) {
			return model.Result[Premium]{}, model.NewError(model.ErrInvalidRequest, WrongListing)
		}
		kind = Daily
	}
	dates := &model.DateRange{Start: min(q.PriceDay, q.ReferenceDay), End: max(q.PriceDay, q.ReferenceDay)}
	r := model.Result[Premium]{Meta: b.meta(dates)}
	r.Meta.Method, r.Meta.Origin = model.MethodCompute, model.OriginDerived
	v := Premium{Listing: q.Listing, Basis: q.Basis, PriceDay: q.PriceDay, ReferenceDay: q.ReferenceDay, AsOf: q.AsOf}
	currency, err := b.currency(ctx, q.Listing, q.PriceDay, q.AsOf)
	if err != nil {
		if ctx.Err() != nil {
			return model.Result[Premium]{}, ctx.Err()
		}
		r.Failures = append(r.Failures, failure("etf.listing", &model.DateRange{Start: q.PriceDay, End: q.PriceDay}, err))
		if q.PriceDay == q.ReferenceDay || q.Basis == CloseToNAV {
			return finish(r)
		}
	} else {
		quote, _, err := b.prices[kind].get(q.Listing, q.PriceDay, q.AsOf)
		if err == nil {
			price := cloneQuote(quote)
			v.Quote = &price
			if issue := marketIssue(quote, currency); issue != "" && issue != PartialBar {
				err = issue
			}
		}
		if err != nil {
			r.Failures = append(r.Failures, failure("etf.price", &model.DateRange{Start: q.PriceDay, End: q.PriceDay}, err))
		}
	}
	if q.Basis == CloseToNAV {
		err = v.netAsset(ctx, q.NAV)
	} else {
		v.FreshSince = copyOf(&q.FreshSince)
		err = v.indicative(ctx, b, currency)
	}
	if ctx.Err() != nil {
		return model.Result[Premium]{}, ctx.Err()
	}
	if err != nil {
		r.Failures = append(r.Failures, failure("etf.reference", &model.DateRange{Start: q.ReferenceDay, End: q.ReferenceDay}, err))
	}
	if q.PriceDay != q.ReferenceDay {
		r.Failures = append(r.Failures, failure("etf.dates", dates, DifferentDay))
	} else if len(r.Failures) == 0 {
		if err := v.calculate(); err != nil {
			r.Failures = append(r.Failures, failure("etf.premium", dates, err))
		}
	}
	if v.Quote != nil || v.NAV != nil || v.IOPV != nil {
		r.Records = []model.Record[Premium]{{Value: v}}
	}
	return finish(r)
}
