package security_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func period[T comparable](key string, value T, from, to model.Date) security.Period[T] {
	return security.Period[T]{
		Key: key, Value: value, Dates: model.DateRange{Start: from, End: to},
		Published: model.Publication{Day: "2024-02-20", Zone: "Asia/Shanghai"},
	}
}

func history(t *testing.T, timelines ...security.Timeline) *security.History {
	t.Helper()
	h, err := security.NewHistory("sample-history", timelines)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// 同一证券的合成历史。每个维度只在自身发生变更时拆行。
func lifecycle() security.Timeline {
	return security.Timeline{
		Scope: sz, ID: "one",
		Listings: []security.Period[security.Listing]{
			period("pre", security.BeforeListing, "2024-02-01", "2024-02-02"),
			period("start", security.Listed, "2024-02-03", "2024-02-06"),
			period("hold", security.ListingSuspended, "2024-02-07", "2024-02-07"),
			period("resume", security.Listed, "2024-02-08", "2024-02-08"),
			period("exit", security.DelistingPeriod, "2024-02-09", "2024-02-10"),
			period("end", security.TradingEnded, "2024-02-11", "2024-02-11"),
			period("removed", security.Delisted, "2024-02-12", "2024-02-14"),
		},
		ShortNames: []security.Period[string]{
			period("old", "雨辰", "2024-02-01", "2024-02-03"),
			period("new", "蓝宇", "2024-02-04", "2024-02-04"),
			period("other", "ST蓝宇", "2024-02-05", "2024-02-05"),
			period("delist", "*ST蓝宇", "2024-02-06", "2024-02-07"),
			period("clear", "蓝宇", "2024-02-08", "2024-02-08"),
			period("exit", "蓝宇退", "2024-02-09", "2024-02-14"),
		},
		FullNames: []security.Period[string]{
			period("old", "雨辰示例", "2024-02-01", "2024-02-02"),
			period("new", "蓝宇示例", "2024-02-03", "2024-02-14"),
		},
		Risks: []security.Period[security.Risk]{
			period("initial", security.NoWarning, "2024-02-01", "2024-02-04"),
			period("other", security.OtherWarning, "2024-02-05", "2024-02-05"),
			period("both", security.BothWarnings, "2024-02-06", "2024-02-06"),
			period("delist", security.DelistingWarning, "2024-02-07", "2024-02-07"),
			period("clear", security.NoWarning, "2024-02-08", "2024-02-14"),
		},
	}
}

func TestLifecycle(t *testing.T) {
	input := lifecycle()
	h := history(t, input)
	input.Listings[0].Value = security.Delisted
	for _, tc := range []struct {
		day         model.Date
		phase       security.Listing
		short, full string
		risk        security.Risk
	}{
		{"2024-02-02", security.BeforeListing, "雨辰", "雨辰示例", security.NoWarning},
		{"2024-02-03", security.Listed, "雨辰", "蓝宇示例", security.NoWarning},
		{"2024-02-04", security.Listed, "蓝宇", "蓝宇示例", security.NoWarning},
		{"2024-02-05", security.Listed, "ST蓝宇", "蓝宇示例", security.OtherWarning},
		{"2024-02-06", security.Listed, "*ST蓝宇", "蓝宇示例", security.BothWarnings},
		{"2024-02-07", security.ListingSuspended, "*ST蓝宇", "蓝宇示例", security.DelistingWarning},
		{"2024-02-08", security.Listed, "蓝宇", "蓝宇示例", security.NoWarning},
		{"2024-02-09", security.DelistingPeriod, "蓝宇退", "蓝宇示例", security.NoWarning},
		{"2024-02-10", security.DelistingPeriod, "蓝宇退", "蓝宇示例", security.NoWarning},
		{"2024-02-11", security.TradingEnded, "蓝宇退", "蓝宇示例", security.NoWarning},
		{"2024-02-12", security.Delisted, "蓝宇退", "蓝宇示例", security.NoWarning},
		{"2024-02-14", security.Delisted, "蓝宇退", "蓝宇示例", security.NoWarning},
	} {
		q := security.HistoryQuery{Scope: sz, ID: "one", Day: tc.day, AsOf: cutoff}
		r, err := h.Lookup(context.Background(), q)
		if err != nil || len(r.Records) != 1 {
			t.Fatalf("%s: %v", tc.day, err)
		}
		v := r.Records[0].Value
		if v.Listing.Value != tc.phase || v.ShortName.Value != tc.short || v.FullName.Value != tc.full || v.Risk.Value != tc.risk {
			t.Errorf("状态与手工历史不符 %s", tc.day)
		}
	}
}

func TestRevisionMovesInterval(t *testing.T) {
	ctx := context.Background()
	original := period("a", security.Listed, "2024-02-03", "2024-02-09")
	original.Planned = "2024-02-02"
	fixed := original
	fixed.Dates.Start = "2024-02-04"
	fixed.Revised = &model.Publication{Day: "2024-02-25", Zone: "Asia/Shanghai"}
	h := history(t, security.Timeline{Scope: sz, ID: "one", Listings: []security.Period[security.Listing]{fixed, original, original}})
	fixed.Revised.Day = "2024-01-01"
	q := security.HistoryQuery{Scope: sz, ID: "one", Day: "2024-02-03"}
	for _, tc := range []struct {
		at   string
		want error
	}{
		{"2024-02-19T23:59:59+08:00", model.ErrNotCovered},
		{"2024-02-24T23:59:59+08:00", model.ErrPartial},
		{"2024-02-25T12:00:00+08:00", model.ErrTimeUncertain},
		{"2024-02-26T00:00:00+08:00", model.ErrNotCovered},
		{"2024-02-24T23:59:59+08:00", model.ErrPartial},
	} {
		q.AsOf, _ = time.Parse(time.RFC3339, tc.at)
		r, err := h.Lookup(ctx, q)
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: %v", tc.at, err)
		}
		if tc.want == model.ErrPartial {
			if len(r.Records) != 1 || r.Records[0].Value.Listing.Value != security.Listed || r.Records[0].Value.Listing.Revised != nil {
				t.Fatalf("更正前应见原版 %s", tc.at)
			}
		} else if len(r.Records) != 0 {
			t.Fatalf("不可见或已移走的原版泄露 %s", tc.at)
		}
	}
	q.Day, q.AsOf = "2024-02-04", cutoff
	r, _ := h.Lookup(ctx, q)
	v := r.Records[0].Value.Listing
	if v.Revised.Day != "2024-02-25" || v.Planned != "2024-02-02" || v.Dates.Start != q.Day {
		t.Fatal("计划日、有效日与更正可见日期混淆")
	}
	q.Day = "2024-02-02"
	if r, err := h.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 0 {
		t.Fatal("不能按原计划日提前上市")
	}
}

func TestHistoryRevisionFirstInstant(t *testing.T) {
	input := lifecycle()
	original := &input.ShortNames[0]
	original.Published = model.Publication{At: moment(t, "2024-02-20T18:00:00")}
	correction := *original
	utc, err := model.ParseInstant("2024-02-20T10:00:00.000Z")
	if err != nil {
		t.Fatal(err)
	}
	correction.Published.At = &utc
	correction.Revised = &model.Publication{At: moment(t, "2024-02-22T18:00:00")}
	correction.Value = "更正名称"
	input.ShortNames = append(input.ShortNames, correction)
	q := security.HistoryQuery{Scope: sz, ID: input.ID, Day: original.Dates.Start, AsOf: correction.Revised.At.Time()}
	r, err := history(t, input).Lookup(context.Background(), q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.ShortName.Value != correction.Value {
		t.Fatal(r, err)
	}
}

func TestHistoryConflictsAndGaps(t *testing.T) {
	ctx := context.Background()
	input := lifecycle()
	extra := period("second", security.NoWarning, "2024-02-06", "2024-02-07")
	extra.Published.Day = "2024-02-24"
	input.Risks = append(input.Risks, extra)
	h := history(t, input)
	q := security.HistoryQuery{Scope: sz, ID: "one", Day: "2024-02-06", AsOf: cutoff}
	r, err := h.Lookup(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, security.ErrHistoryConflict) ||
		len(r.Failures) != 1 || r.Failures[0].Object != "risk" || r.Records[0].Value.Risk != nil || r.Records[0].Value.Listing.Value != security.Listed {
		t.Fatalf("仅风险状态冲突: %v", err)
	}
	q.AsOf = time.Date(2024, 2, 23, 0, 0, 0, 0, time.UTC)
	if r, err := h.Lookup(ctx, q); err != nil || r.Records[0].Value.Risk.Value != security.BothWarnings {
		t.Fatalf("未来冲突影响较早查询: %v", err)
	}
	current := period("snapshot", security.Delisted, "2024-02-20", "2024-02-20")
	h = history(t, security.Timeline{Scope: sz, ID: "one", Listings: []security.Period[security.Listing]{current}})
	if r, err := h.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) > 0 {
		t.Fatalf("当前快照污染历史: %v", err)
	}
	input.Risks[0].Dates.End = "2024-01-01"
	if _, err := security.NewHistory("sample-history", []security.Timeline{input}); !errors.Is(err, model.ErrData) {
		t.Fatalf("反向区间未拒绝: %v", err)
	}
}

func TestHistoryEndpoints(t *testing.T) {
	ctx := context.Background()
	client := guanchao.NewClient()
	h := history(t, lifecycle(), security.Timeline{Scope: bj, ID: "one", Risks: []security.Period[security.Risk]{
		period("only", security.NoWarning, "2024-02-01", "2024-02-07"),
	}})
	if err := h.RegisterListing(client); err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterRisk(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "sample-history", Method: model.MethodCustom}
	q := security.HistoryQuery{Scope: sz, ID: "one", Day: "2024-02-06", AsOf: cutoff}
	r, err := guanchao.Query(ctx, client, security.ListingEndpoint(), sel, q)
	if err != nil || r.Records[0].Value.Listing.Value != security.Listed || r.Records[0].Value.Risk != nil {
		t.Fatalf("上市与名称查询: %v", err)
	}
	q.Scope = bj
	r, err = guanchao.Query(ctx, client, security.RiskEndpoint(), sel, q)
	if err != nil || r.Records[0].Value.Risk.Value != security.NoWarning || r.Records[0].Value.Listing != nil {
		t.Fatalf("只查指定场所的风险: %v", err)
	}
	if err := guanchao.Check(client, security.ListingEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("不能注册无上市状态的场所: %v", err)
	}
}

func TestDelistedIdentityFromHistoricalDirectory(t *testing.T) {
	ctx := context.Background()
	past := sample(sz, "one", "000007")
	past.Dates = model.DateRange{Start: "2024-02-09", End: "2024-02-11"}
	past.Entries[0].ShortName = "蓝宇退"
	current := security.Snapshot{
		Scope: sz, Complete: true,
		Dates:     model.DateRange{Start: "2024-02-12", End: "2024-02-14"},
		Published: model.Publication{Day: "2024-02-12", Zone: "Asia/Shanghai"},
	}
	d := directory(t, []security.Snapshot{past, current}, sz)
	q := security.Query{Market: sz.Market, Venue: sz.Venue, Asset: sz.Asset, Code: "000007", Day: "2024-02-10", AsOf: cutoff}
	old, err := d.Resolve(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	q.Day = "2024-02-12"
	if _, err = d.Resolve(ctx, q); !errors.Is(err, model.ErrCodeNotFound) {
		t.Fatalf("摘牌后名录应已移除该代码: %v", err)
	}
	h := history(t, lifecycle())
	r, err := h.Lookup(ctx, security.HistoryQuery{Scope: sz, ID: old.ID, Day: q.Day, AsOf: q.AsOf})
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Listing.Value != security.Delisted {
		t.Fatalf("历史身份在摘牌后仍应可查: %v", err)
	}
}
