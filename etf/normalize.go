package etf

import (
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func (s Stamp) valid(intraday bool) bool {
	meta := model.Provenance{Source: s.Source, Method: model.MethodCustom, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Coverage: model.Coverage{Market: s.Key.Market, Dates: &model.DateRange{Start: s.Day, End: s.Day}}}
	if !s.Listing.valid() || meta.Validate() != nil || strings.TrimSpace(s.Version) == "" || intraday != (s.At != nil) {
		return false
	}
	if _, err := model.LatestPublished([]model.VersionTimes{{Published: s.Published}}); err != nil {
		return false
	}
	if intraday {
		day, err := model.DateAt(s.At.Time(), "Asia/Shanghai")
		return err == nil && day == s.Day && s.Published.At != nil && !s.Published.At.Time().Before(s.At.Time())
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return false
	}
	start, err := time.ParseInLocation(time.DateOnly, string(s.Day), loc)
	if err != nil {
		return false
	}
	visible, _ := s.Published.VisibleAt(start.Add(-time.Nanosecond))
	return !visible
}

func convert(v model.Value, u model.Unit, spec *model.QuantitySpec) (model.Conversion, error) {
	if v.Number != nil && v.Number.Sign() < 0 {
		return model.Conversion{}, model.ErrInvalidValue
	}
	return v.Convert(u, spec)
}

func normalize(in QuoteInput) (Quote, error) {
	if in.Kind != Daily && in.Kind != Snapshot || !in.Stamp.valid(in.Kind == Snapshot) ||
		in.Kind == Daily && in.Status != stock.Final && in.Status != stock.Provisional ||
		in.Kind == Snapshot && in.Status != "" {
		return Quote{}, model.ErrData
	}
	if in.Basis != stock.Unadjusted {
		return Quote{}, stock.ErrPriceBasis
	}
	q := Quote{Stamp: in.Stamp.clone(), Kind: in.Kind, Basis: in.Basis, Status: in.Status, Lot: copyOf(in.Lot)}
	var err error
	q.Price, err = convert(in.Price, model.UnitCurrency, nil)
	if err != nil {
		return Quote{}, err
	}
	for _, f := range []struct {
		src *model.Value
		dst **model.Conversion
	}{
		{in.Open, &q.Open}, {in.High, &q.High}, {in.Low, &q.Low}, {in.Amount, &q.Amount},
	} {
		if f.src == nil {
			continue
		}
		if f.src.Currency != in.Price.Currency {
			return Quote{}, model.ErrInvalidCurrency
		}
		v, err := convert(*f.src, model.UnitCurrency, nil)
		if err != nil {
			return Quote{}, err
		}
		*f.dst = &v
	}
	if in.Volume != nil {
		if in.Volume.Unit != model.UnitFundShare && in.Volume.Unit != model.UnitTenThousandFundShares && in.Volume.Unit != model.UnitLot {
			return Quote{}, model.ErrUnitMismatch
		}
		v, err := convert(*in.Volume, model.UnitFundShare, in.Lot)
		if err != nil {
			return Quote{}, err
		}
		q.Volume = &v
	}
	if in.Lot != nil && (in.Volume == nil || in.Volume.Unit != model.UnitLot) {
		return Quote{}, model.ErrUnitMismatch
	}
	for _, v := range []*model.Conversion{q.Low, q.Open, &q.Price, q.High} {
		if v == nil || v.Normalized.Number == nil || v.Normalized.Number.Sign() == 0 {
			continue
		}
		if above(v, q.High) || above(q.Low, v) {
			return Quote{}, model.ErrInvalidValue
		}
	}
	return q, nil
}

func above(a, b *model.Conversion) bool {
	return positive(a) && positive(b) && a.Normalized.Number.Cmp(*b.Normalized.Number) > 0
}
func positive(v *model.Conversion) bool {
	return v != nil && v.Normalized.Number != nil && v.Normalized.Number.Sign() > 0
}

func marketIssue(q Quote, c model.Currency) Issue {
	switch {
	case q.Price.Normalized.Currency != c:
		return DifferentCurrency
	case !positive(&q.Price):
		return InvalidPrice
	case q.Kind == Daily && q.Status != stock.Final:
		return Unfinished
	case q.Kind == Daily && (!positive(q.Open) || !positive(q.Low) || !positive(q.High) || q.Volume == nil || q.Volume.Normalized.Number == nil || q.Amount == nil || q.Amount.Normalized.Number == nil):
		return PartialBar
	default:
		return ""
	}
}

func cloneValue(v model.Conversion) model.Conversion {
	v.Source.Number = copyOf(v.Source.Number)
	v.Normalized.Number = copyOf(v.Normalized.Number)
	v.Spec = copyOf(v.Spec)
	return v
}

func cloneQuote(q Quote) Quote {
	q.Stamp = q.Stamp.clone()
	q.Price = cloneValue(q.Price)
	q.Lot = copyOf(q.Lot)
	for _, field := range []**model.Conversion{&q.Open, &q.High, &q.Low, &q.Volume, &q.Amount} {
		if *field != nil {
			v := cloneValue(**field)
			*field = &v
		}
	}
	return q
}
