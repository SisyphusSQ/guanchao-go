package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func unit(raw string, u model.Unit) *model.Value {
	var currency model.Currency
	if u == model.UnitCurrency || u == model.UnitTenThousand {
		currency = model.CurrencyCNY
	}
	v, err := model.ParseValue(raw, u, currency)
	if err != nil {
		panic(err)
	}
	return &v
}

func notice(stage finance.Stage, at string, b finance.Band) finance.Notice {
	return finance.Notice{Report: report(), Stage: stage, Version: "v1", Published: exact(at), Reference: "sample-" + string(stage),
		Figures: []finance.Figure{{Account: finance.ParentProfit, Label: "归母净利润", Value: b, Direction: "减少", Reason: "合成情形",
			Prior: &finance.ComparisonPeriod{Period: model.DateRange{Start: "2023-01-01", End: "2023-03-31"}, Value: *unit("6", model.UnitTenThousand)}}}}
}

func syntheticTimeline() []finance.Notice {
	first := notice(finance.Guidance, "2024-04-01T16:00:00+08:00", finance.Band{Upper: unit("2", model.UnitTenThousand)})
	revision := notice(finance.Guidance, "2024-04-04T16:00:00+08:00", finance.Band{Lower: unit("-2", model.UnitTenThousand), Upper: unit("-12000", model.UnitCurrency)})
	revision.Version, revision.Replaces, revision.Reference = "v2", "v1", "sample-revision"
	revision.Figures[0].Change = &finance.Band{Lower: unit("-140", model.UnitPercent), Upper: unit("-120", model.UnitPercent)}
	revision.Figures[0].Direction = "首次亏损"
	flash := notice(finance.Flash, "2024-04-04T17:00:00+08:00", finance.Band{Point: unit("-13680", model.UnitCurrency)})
	formal := notice(finance.Formal, "2024-04-20T17:00:00+08:00", finance.Band{Point: unit("-14320", model.UnitCurrency)})
	formal.Figures = append(formal.Figures, finance.Figure{Label: "基本每股收益", Indicator: finance.BasicEPS, Value: finance.Band{Point: unit("-0.01", model.UnitCurrency)}},
		finance.Figure{Label: "稀释每股收益", Indicator: finance.DilutedEPS, Value: finance.Band{Point: unit("-0.01", model.UnitCurrency)}},
		finance.Figure{Label: "加权平均净资产收益率", Indicator: finance.WeightedROE, Value: finance.Band{Point: unit("-1.5", model.UnitPercent)}})
	return []finance.Notice{formal, flash, revision, first}
}

func TestNoticeHistory(t *testing.T) {
	input := syntheticTimeline()
	d, err := finance.NewDisclosures("company", append(input, input[1]))
	if err != nil {
		t.Fatal(err)
	}
	*input[2].Figures[0].Value.Lower.Number = model.DecimalFromInt(99)
	ctx := context.Background()
	q := finance.DisclosureQuery{Report: report()}
	for _, tt := range []struct {
		stamp   string
		count   int
		version string
	}{
		{"2024-04-01T15:59:59+08:00", 0, ""},
		{"2024-04-01T16:00:00+08:00", 1, "v1"},
		{"2024-04-04T16:00:00+08:00", 1, "v2"},
		{"2024-04-04T17:00:00+08:00", 2, "v2"},
		{"2024-04-20T17:00:00+08:00", 3, "v2"},
	} {
		q.AsOf = instant(tt.stamp).Time()
		r, err := d.Lookup(ctx, q)
		if len(r.Records) != tt.count || tt.count == 3 && err != nil ||
			tt.count < 3 && !errors.Is(err, model.ErrNotCovered) {
			t.Fatal(tt, err)
		}
		if tt.count == 0 {
			continue
		}
		n := r.Records[0].Value
		f := n.Figures[0]
		if n.Version != tt.version || f.Value.Point != nil || f.Reason == "" || f.Prior == nil {
			t.Fatal(tt)
		}
		if n.Version == "v1" {
			if f.Value.Lower != nil {
				t.Fatal("单侧界限丢失")
			}
		} else {
			wantDecimal(t, f.Value.Lower.Number, "-2")
			wantDecimal(t, f.Change.Upper.Number, "-120")
			*f.Change.Upper.Number = model.DecimalFromInt(0)
		}
		if tt.count > 1 {
			wantDecimal(t, r.Records[1].Value.Figures[0].Value.Point.Number, "-13680")
		}
		if tt.count > 2 {
			final := r.Records[2].Value
			if final.Stage != finance.Formal || len(final.Figures) != 4 || final.Figures[2].Indicator.Per() != model.UnitShare {
				t.Fatal("指标合并")
			}
			wantDecimal(t, final.Figures[0].Value.Point.Number, "-14320")
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	}
	c := guanchao.NewClient()
	if err := d.RegisterGuidance(c); err != nil {
		t.Fatal(err)
	}
	if err := d.RegisterFlash(c); err != nil {
		t.Fatal(err)
	}
	q.History = true
	sel := guanchao.Selection{Source: "company", Method: model.MethodCustom}
	r, err := guanchao.Query(ctx, c, finance.GuidanceEndpoint(), sel, q)
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Version != "v1" || r.Records[1].Value.Version != "v2" {
		t.Fatal(err)
	}
	r, err = guanchao.Query(ctx, c, finance.FlashEndpoint(), sel, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Stage != finance.Flash {
		t.Fatal(err)
	}
}

func TestFutureStageDoesNotChangeCoverage(t *testing.T) {
	rows := syntheticTimeline()
	q := finance.DisclosureQuery{Report: report(), AsOf: instant("2024-04-01T16:00:00+08:00").Time()}
	for _, releases := range [][]finance.Notice{rows[3:], rows} {
		index, err := finance.NewDisclosures("source", releases)
		if err != nil {
			t.Fatal(err)
		}
		r, err := index.Lookup(context.Background(), q)
		if r.Completeness != model.Partial || len(r.Failures) != 2 || !errors.Is(err, model.ErrNotCovered) ||
			len(r.Records) != 1 || r.Records[0].Value.Version != "v1" {
			t.Fatal("补录未来材料误改历史覆盖", err)
		}
	}
}

func TestNoticeLimits(t *testing.T) {
	ctx := context.Background()
	rows := syntheticTimeline()
	rows[2].Published = model.Publication{Day: "2024-04-04", Zone: "Asia/Shanghai"}
	q := finance.DisclosureQuery{Report: report(), AsOf: instant("2024-04-04T18:00:00+08:00").Time()}
	d, err := finance.NewDisclosures("company", rows[1:])
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Lookup(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 || len(r.Failures) != 2 || r.Records[0].Value.Stage != finance.Flash {
		t.Fatal(err)
	}
	q.AsOf = time.Time{}
	if _, err := d.Lookup(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	for _, edit := range []func(*finance.Notice){
		func(n *finance.Notice) { n.Stage = finance.Formal },
		func(n *finance.Notice) { n.Figures[0].Value.Lower = unit("-1", model.UnitTenThousand) },
		func(n *finance.Notice) { n.Figures[0].Value.Upper.Currency = "HKD" },
		func(n *finance.Notice) { n.Figures[0].Indicator = finance.BasicEPS },
		func(n *finance.Notice) { n.Figures[0].Value.Lower = unit("", model.UnitTenThousand) },
	} {
		v := syntheticTimeline()[2]
		edit(&v)
		if _, err := finance.NewDisclosures("company", []finance.Notice{v}); err == nil {
			t.Fatal("错误口径进入时间线")
		}
	}
}

func TestMissingNoticePredecessor(t *testing.T) {
	d, err := finance.NewDisclosures("source", syntheticTimeline()[2:3])
	if err != nil {
		t.Fatal(err)
	}
	q := finance.DisclosureQuery{Report: report(), AsOf: instant("2024-04-04T16:00:00+08:00").Time(), History: true}
	r, err := d.Lookup(context.Background(), q, finance.Guidance)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 || r.Records[0].Value.Replaces != "v1" {
		t.Fatal(err)
	}
}

func TestWithdrawalLeavesPreviousCutoffs(t *testing.T) {
	original := syntheticTimeline()[3]
	withdrawn := original
	withdrawn.Withdrawn = true
	withdrawn.Figures = nil
	withdrawn.Replaces, withdrawn.Version, withdrawn.Reference = original.Version, "withdrawn", "notice-2"
	withdrawn.Published = model.Publication{Day: "2024-04-05", Zone: "Asia/Shanghai"}
	d, err := finance.NewDisclosures("company", []finance.Notice{withdrawn, original})
	if err != nil {
		t.Fatal(err)
	}
	q := finance.DisclosureQuery{Report: original.Report}
	for _, day := range []int{4, 5, 6} {
		q.AsOf = time.Date(2024, 4, day, 4, 0, 0, 0, time.UTC)
		r, err := d.Lookup(t.Context(), q, finance.Guidance)
		if day == 5 {
			if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 0 {
				t.Fatal(r, err)
			}
			continue
		}
		if err != nil || len(r.Records) != 1 || r.Records[0].Value.Withdrawn != (day == 6) {
			t.Fatal(r, err)
		}
	}
	q.History = true
	r, err := d.Lookup(t.Context(), q, finance.Guidance)
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Figures[0].Value.Upper == nil || len(r.Records[1].Value.Figures) != 0 {
		t.Fatal(r, err)
	}
	bad := withdrawn
	bad.Replaces = ""
	if _, err := finance.NewDisclosures("company", []finance.Notice{bad}); !errors.Is(err, finance.ErrInvalidDisclosure) {
		t.Fatal(err)
	}
	bad = withdrawn
	bad.Figures = original.Figures
	if _, err := finance.NewDisclosures("company", []finance.Notice{bad}); !errors.Is(err, finance.ErrInvalidDisclosure) {
		t.Fatal(err)
	}
}
