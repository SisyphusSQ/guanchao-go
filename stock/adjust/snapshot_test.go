package adjust_test

import (
	"errors"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/adjust"
)

func TestObservedOnly(t *testing.T) {
	daily := quotes(t)
	stamp, _ := model.ParseInstant("2024-08-01T00:00:00Z")
	meta := daily.Result.Meta
	meta.Collected = &stamp
	factors := model.Result[adjust.Factor]{Meta: meta, Completeness: model.Complete}
	for i := range daily.Result.Records {
		r := &daily.Result.Records[i]
		r.Meta = &meta
		r.Value.Status = stock.Provisional
		f := sourceFactor(t, r.Value.Date, "1")
		if i == 0 {
			f.Value = value(t, "1.25", model.UnitRatio)
		}
		f.Published = model.Publication{}
		factors.Records = append(factors.Records, model.Record[adjust.Factor]{Meta: &meta, Value: f})
	}
	q := query(adjust.Forward)
	if _, err := adjust.Preview(t.Context(), daily, q, adjust.Input{}, &factors); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("允许历史试算", err)
	}
	q.AsOf = time.Time{}
	s, err := adjust.Preview(t.Context(), daily, q, adjust.Input{}, &factors)
	if err != nil || s.Anchor != dates.End || s.Result.Meta.Source != "stock-adjust-preview" || s.Factors.Meta.Collected.String() != stamp.String() {
		t.Fatal(err, s)
	}
	first := s.Result.Records[0].Value
	if first.Raw.Status != stock.Provisional || first.Ratio.Cmp(big.NewRat(4, 5)) != 0 || first.Published != (model.Publication{}) || first.Raw.Close.Source.Number.String() != "120" {
		t.Fatal(first)
	}
	factors.Records[0].Value.Version = "other"
	if _, err := adjust.Preview(t.Context(), daily, q, adjust.Input{}, &factors); !errors.Is(err, adjust.ErrFactorConflict) {
		t.Fatal("允许混版", err)
	}
	factors.Records = factors.Records[1:]
	s, err = adjust.Preview(t.Context(), daily, q, adjust.Input{}, &factors)
	if !errors.Is(err, adjust.ErrMissingFactor) || s.Result.Records[0].Value.Adjusted != nil || s.Result.Records[0].Value.Raw.Date != dates.Start {
		t.Fatal(err, s)
	}
	q.Direction = adjust.Backward
	s, err = adjust.Preview(t.Context(), daily, q, adjust.Input{}, &factors)
	if !errors.Is(err, adjust.ErrMissingFactor) || s.Result.Records[0].Value.Adjusted == nil || s.Result.Records[4].Value.Adjusted != nil {
		t.Fatal(err, s)
	}
}

func TestDifferentialTerms(t *testing.T) {
	raw := quotes(t)
	issued := value(t, "50810642", model.UnitShare)
	cash := action(t, equity.CashDividend, "1", 10, mid)
	transfer := action(t, equity.Capitalization, "4", 10, mid)
	transfer.Issued = &issued
	d := &adjust.DistributionBasis{PlanID: "dist", Version: "first", Reference: "announcement", Total: value(t, "128459054", model.UnitShare), IssuedRounding: model.RoundTowardZero, Eligible: value(t, "127026606", model.UnitShare), Scale: 7, Rounding: model.RoundTowardZero, Published: day("2024-06-26")}
	input := adjust.Input{ExDates: []adjust.ExDate{{Date: mid, Previous: "2024-07-02", Distribution: d}}, Actions: book(t, plan("dist", cash, transfer))}
	q := query(adjust.Forward)
	s, err := adjust.Prices(t.Context(), raw, q, input)
	if err != nil || s.Steps[0].ReferencePrice.Cmp(big.NewRat(1_000_000_000-988848, 13_955_395)) != 0 || !slices.ContainsFunc(s.Steps[0].Events, func(e equity.Event) bool {
		return e.Action.Kind == equity.CashDividend && e.PerShare.Cmp(big.NewRat(1, 10)) == 0
	}) {
		t.Fatal(err, s)
	}
	d.Published = day("2024-07-08")
	s, err = adjust.Prices(t.Context(), raw, q, input)
	if !errors.Is(err, adjust.ErrMissingFactor) || s.Steps[0].Distribution != nil || s.Steps[0].Multiplier != nil {
		t.Fatal("提前使用分母", err, s)
	}
	d.Published = day("2024-06-26")
	d.Eligible = value(t, "127026610", model.UnitShare)
	if _, err := adjust.Prices(t.Context(), raw, q, input); !errors.Is(err, adjust.ErrTerms) {
		t.Fatal("实发冲突", err)
	}
	input.ExDates[0].Distribution = nil
	if _, err := adjust.Prices(t.Context(), raw, q, input); !errors.Is(err, adjust.ErrMissingFactor) {
		t.Fatal("缺少分母", err)
	}
}

func TestObservedBeforeSessionDate(t *testing.T) {
	daily := quotes(t)
	q := query(adjust.Forward)
	q.AsOf = time.Time{}
	early, _ := model.ParseInstant("2024-07-04T15:59:59Z")
	midnight, _ := model.ParseInstant("2024-07-04T16:00:00Z")
	meta := daily.Result.Meta
	meta.Collected = &early
	for i := range daily.Result.Records {
		daily.Result.Records[i].Meta = &meta
	}
	noEvents := adjust.Input{ExDates: []adjust.ExDate{}}
	s, err := adjust.Preview(t.Context(), daily, q, noEvents, nil)
	if !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, adjust.ErrAnchor) || s.Anchor != "" {
		t.Errorf("上海前一日取得原价竟得锚点 %q, err=%v", s.Anchor, err)
	}
	meta.Collected = &midnight
	s, err = adjust.Preview(t.Context(), daily, q, noEvents, nil)
	if err != nil || s.Anchor != dates.End {
		t.Fatal(s.Anchor, err)
	}
	f := sourceFactor(t, dates.End, "1.23")
	f.Published = model.Publication{}
	raw := model.Result[adjust.Factor]{Meta: meta, Records: []model.Record[adjust.Factor]{{Value: f}}, Completeness: model.Complete}
	raw.Meta.Collected = &early
	s, err = adjust.Preview(t.Context(), daily, q, adjust.Input{}, &raw)
	if !errors.Is(err, model.ErrInvalidTime) || s.Result.Records[4].Value.Adjusted != nil {
		t.Errorf("因子早于行情日期, err=%v", err)
	}
}
