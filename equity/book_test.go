package equity_test

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	stock = model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}
	june  = model.DateRange{Start: "2024-06-01", End: "2024-06-30"}
)

func instant(t *testing.T, s string) model.Instant {
	t.Helper()
	stamp, err := model.ParseInstant(s)
	if err != nil {
		t.Fatal(err)
	}
	return stamp
}

func value(t *testing.T, text string, u model.Unit, c model.Currency) model.Value {
	t.Helper()
	v, err := model.ParseValue(text, u, c)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func base(n int64) *model.Decimal {
	v := model.DecimalFromInt(n)
	return &v
}

func plan(t *testing.T, name, version, replaces, stamp string, stage equity.Stage, actions ...equity.Action) equity.Plan {
	t.Helper()
	at := instant(t, stamp)
	return equity.Plan{Disclosure: equity.Disclosure{
		ID: stock, PlanID: name, Version: version, Replaces: replaces, Reference: name + "-" + version,
		Published: model.Publication{At: &at},
	}, Stage: stage, Actions: actions}
}

func book(t *testing.T, plans ...equity.Plan) *equity.Book {
	t.Helper()
	b, err := equity.NewBook("my-notices", plans)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestActionEnvironments(t *testing.T) {
	cash := equity.Action{Kind: equity.CashDividend, Tax: equity.Gross, Base: base(10), Amount: value(t, "1.40", model.UnitCurrency, "CNY"), Dates: equity.Dates{Ex: "2024-06-04"}}
	b := book(t, plan(t, "annual", "final", "", "2024-05-30T17:00:00+08:00", equity.Implemented, cash))
	sel := guanchao.Selection{Source: "my-notices", Method: model.MethodCustom}
	at := instant(t, "2024-06-04T10:00:00+08:00").Time()
	planQuery := equity.PlanQuery{ID: stock, AsOf: at}
	eventQuery := equity.EventQuery{ID: stock, Dates: june, By: equity.ExDate, AsOf: at}
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	for _, tc := range []struct {
		name          string
		plans, events guanchao.Environment
	}{
		{"local", 0, 0},
		{"plans_only", env, guanchao.Server | guanchao.Offline},
		{"events_only", guanchao.Server | guanchao.Scheduled, env},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := guanchao.NewClient(guanchao.WithEnvironment(env))
			if tc.plans == 0 {
				if err := b.RegisterPlans(c); err != nil {
					t.Fatal(err)
				}
				if err := b.RegisterEvents(c); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := b.RegisterPlansFor(c, tc.plans); err != nil {
					t.Fatal(err)
				}
				if err := b.RegisterEventsFor(c, tc.events); err != nil {
					t.Fatal(err)
				}
			}
			p, err := guanchao.Query(t.Context(), c, equity.PlanEndpoint(), sel, planQuery)
			if tc.plans == env {
				if err != nil || len(p.Records) != 1 || p.Records[0].Value.Version != "final" {
					t.Fatal(p, err)
				}
				missing := planQuery
				missing.PlanID = "not-declared"
				if _, err := guanchao.Query(t.Context(), c, equity.PlanEndpoint(), sel, missing); !errors.Is(err, model.ErrNotCovered) {
					t.Fatal(err)
				}
			} else if !errors.Is(err, model.ErrUnsupported) || len(p.Records) != 0 {
				t.Fatal(p, err)
			}
			e, err := guanchao.Query(t.Context(), c, equity.EventEndpoint(), sel, eventQuery)
			if tc.events == env {
				if err != nil || len(e.Records) != 1 || e.Records[0].Value.Date != "2024-06-04" {
					t.Fatal(e, err)
				}
				missing := eventQuery
				missing.By = equity.CreditDate
				if _, err := guanchao.Query(t.Context(), c, equity.EventEndpoint(), sel, missing); !errors.Is(err, equity.ErrMissingDate) {
					t.Fatal(err)
				}
			} else if !errors.Is(err, model.ErrUnsupported) || len(e.Records) != 0 {
				t.Fatal(e, err)
			}
		})
	}
}

func TestDisclosureReplay(t *testing.T) {
	cash := equity.Action{Kind: equity.CashDividend, Tax: equity.Gross, Base: base(10), Amount: value(t, "1.40", model.UnitCurrency, "CNY")}
	first := plan(t, "annual", "pre", "", "2024-03-01T18:00:00+08:00", equity.Proposed, cash)
	cash.Amount = value(t, "245", model.UnitCent, "CNY")
	revision := plan(t, "annual", "edited", "pre", "2024-04-01T18:00:00+08:00", equity.Revised, cash)
	approved := plan(t, "annual", "ok", "edited", "2024-05-01T18:00:00+08:00", equity.Approved, cash)
	cash.Dates = equity.Dates{Record: "2024-06-03", Ex: "2024-06-04", Effective: "2024-06-04", Credit: "2024-06-07"}
	cash.Reference = "cash-notice"
	bonus := equity.Action{Kind: equity.BonusShares, Base: base(10), Amount: value(t, "2", model.UnitShare, ""),
		Reference: "stock-notice", Dates: equity.Dates{Record: "2024-06-03", Ex: "2024-06-04", Effective: "2024-06-04", Listing: "2024-06-05", Credit: "2024-06-06"}}
	done := plan(t, "annual", "final", "ok", "2024-05-30T17:00:00+08:00", equity.Implemented, cash, bonus, bonus)
	early := book(t, first)
	b := book(t, done, revision, first, done, approved)
	ctx := context.Background()
	client := guanchao.NewClient()
	if err := b.RegisterPlans(client); err != nil {
		t.Fatal(err)
	}
	if err := b.RegisterEvents(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "my-notices", Method: model.MethodCustom}

	for _, tc := range []struct {
		asOf  string
		stage equity.Stage
		raw   string
	}{
		{"2024-04-01T17:59:59+08:00", equity.Proposed, "1.40"},
		{"2024-04-01T18:00:00+08:00", equity.Revised, "245"},
		{"2024-05-30T10:00:00+08:00", equity.Approved, "245"},
	} {
		q := equity.PlanQuery{ID: stock, AsOf: instant(t, tc.asOf).Time()}
		got, err := guanchao.Query(ctx, client, equity.PlanEndpoint(), sel, q)
		if err != nil || len(got.Records) != 1 || got.Records[0].Value.Stage != tc.stage || got.Records[0].Value.Actions[0].Amount.Number.String() != tc.raw {
			t.Fatalf("时点 %s %v %v", tc.asOf, got, err)
		}
		if tc.stage == equity.Proposed {
			before, err := early.Plans(ctx, q)
			if err != nil || before.Records[0].Value.Version != got.Records[0].Value.Version {
				t.Fatal("后来披露改变了早期结果")
			}
		}
	}
	late := instant(t, "2024-06-08T09:00:00+08:00").Time()
	history, err := b.Plans(ctx, equity.PlanQuery{ID: stock, PlanID: "annual", AsOf: late, History: true})
	if err != nil || len(history.Records) != 4 || history.Records[0].Value.Version != "pre" || len(history.Records[3].Value.Actions) != 2 {
		t.Fatalf("版本链或去重 %v %v", history, err)
	}

	q := equity.EventQuery{ID: stock, Dates: june, By: equity.ExDate, AsOf: instant(t, "2024-06-03T15:59:59Z").Time()}
	future, err := guanchao.Query(ctx, client, equity.EventEndpoint(), sel, q)
	if err != nil || !future.Empty() {
		t.Fatal("实施公告提前变成除权事件", err)
	}
	q.AsOf = instant(t, "2024-06-04T09:30:00+08:00").Time()
	got, err := guanchao.Query(ctx, client, equity.EventEndpoint(), sel, q)
	if err != nil || len(got.Records) != 2 {
		t.Fatal(got, err)
	}
	for _, row := range got.Records {
		e := row.Value
		if e.Date != "2024-06-04" || e.Version != "final" || e.Action.Base.String() != "10" {
			t.Fatal("实施版本或基数错误")
		}
		switch e.Action.Kind {
		case equity.CashDividend:
			if e.PerShare.Cmp(big.NewRat(245, 1000)) != 0 || e.Action.Tax != equity.Gross || e.Action.Reference != "cash-notice" {
				t.Fatal(e)
			}
		case equity.BonusShares:
			if e.PerShare.Cmp(big.NewRat(1, 5)) != 0 || e.Action.Reference != "stock-notice" {
				t.Fatal(e)
			}
		}
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		by   equity.DateKind
		days []model.Date
	}{
		{equity.RecordDate, []model.Date{"2024-06-03", "2024-06-03"}},
		{"", []model.Date{"2024-06-04", "2024-06-04"}},
		{equity.ListingDate, []model.Date{"2024-06-05"}},
		{equity.CreditDate, []model.Date{"2024-06-06", "2024-06-07"}},
	} {
		q.AsOf, q.By = late, test.by
		result, err := b.Events(ctx, q)
		var days []model.Date
		for _, record := range result.Records {
			days = append(days, record.Value.Date)
		}
		if err != nil || !slices.Equal(days, test.days) {
			t.Fatalf("日期 %v %v %v", test.by, days, err)
		}
	}
	q.Kinds = []equity.Kind{equity.CashDividend}
	q.AsOf = instant(t, "2024-06-06T23:59:59+08:00").Time()
	if r, err := b.Events(ctx, q); err != nil || !r.Empty() {
		t.Fatal("未到现金到账日", err)
	}
}

func TestUnknownAndConflictingVersions(t *testing.T) {
	split := equity.Action{Kind: equity.Split, Amount: value(t, "1", model.UnitShare, ""), Base: base(3), Dates: equity.Dates{Effective: "2024-06-01"}}
	one := plan(t, "split", "v1", "", "2024-04-01T11:00:00Z", equity.Implemented, split)
	next := plan(t, "split", "v2", "v1", "2024-06-02T11:00:00Z", equity.Cancelled)
	next.Published = model.Publication{Day: "2024-06-02", Zone: "Asia/Shanghai"}
	b := book(t, next, one)
	q := equity.EventQuery{ID: stock, Dates: june, AsOf: instant(t, "2024-06-01T15:00:00+08:00").Time()}
	ctx := context.Background()
	before, err := b.Events(ctx, q)
	if err != nil || len(before.Records) != 1 || before.Records[0].Value.PerShare.Cmp(big.NewRat(1, 3)) != 0 {
		t.Fatal("三股合一失真", err)
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 1)
	if r, err := b.Events(ctx, q); !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) > 0 {
		t.Fatal("日期级撤销未阻止盘中取旧版", err)
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 1)
	if r, err := b.Events(ctx, q); err != nil || !r.Empty() {
		t.Fatal("撤销后仍有效", err)
	}
	branch := plan(t, "split", "branch", "v1", "2024-06-03T05:00:00Z", equity.Implemented, split)
	if _, err := book(t, branch, one, next).Events(ctx, q); !errors.Is(err, equity.ErrPlanConflict) {
		t.Fatalf("分支 %v", err)
	}
	conflict := one
	conflict.Actions = []equity.Action{split}
	conflict.Actions[0].Base = base(4)
	if _, err := book(t, one, conflict).Events(ctx, q); !errors.Is(err, equity.ErrPlanConflict) {
		t.Fatalf("同版冲突 %v", err)
	}
}

func TestPlannedAndPostponed(t *testing.T) {
	date := equity.Dates{Effective: "2024-06-03", Ex: "2024-06-03"}
	a := equity.Action{Kind: equity.Capitalization, Base: base(10), Amount: value(t, "4", model.UnitShare, ""), Dates: date}
	prev := plan(t, "deferred", "published", "", "2024-05-01T10:00:00Z", equity.Implemented, a)
	moved := plan(t, "deferred", "postpone", "published", "2024-06-01T10:00:00Z", equity.Postponed, a)
	approved := plan(t, "approved", "yes", "", "2024-05-01T10:00:00Z", equity.Approved, a)
	proposed := plan(t, "proposed", "first", "", "2024-05-01T10:00:00Z", equity.Proposed, a)
	onlyDates := a
	onlyDates.Dates, onlyDates.Planned = equity.Dates{}, date
	unconfirmed := plan(t, "estimate", "notice", "", "2024-05-31T11:00:00Z", equity.Implemented, onlyDates)
	ctx := context.Background()
	q := equity.EventQuery{ID: stock, Dates: june, AsOf: instant(t, "2024-06-18T15:00:00+08:00").Time()}
	if r, err := book(t, prev, moved, approved, proposed).Events(ctx, q); err != nil || !r.Empty() {
		t.Fatalf("计划提前生效 %v %v", r, err)
	}
	if r, err := book(t, unconfirmed).Events(ctx, q); !errors.Is(err, equity.ErrMissingDate) || len(r.Records) > 0 {
		t.Fatalf("计划日被挪用 %v", err)
	}
	q.AsOf = instant(t, "2024-06-01T12:00:00Z").Time()
	if r, err := book(t, unconfirmed).Events(ctx, q); err != nil || !r.Empty() {
		t.Fatal("计划日期尚未到达", err)
	}
	a.Dates.Effective, a.Dates.Ex = "2024-06-21", "2024-06-21"
	final := plan(t, "deferred", "real", "postpone", "2024-06-20T10:00:00Z", equity.Implemented, a)
	q.AsOf = q.AsOf.Add(21 * 24 * time.Hour)
	got, err := book(t, prev, moved, final, final).Events(ctx, q)
	if err != nil || len(got.Records) != 1 || got.Records[0].Value.Date != "2024-06-21" {
		t.Fatal("延期执行", err)
	}
}

func TestIssuanceAndMissingBasis(t *testing.T) {
	price := value(t, "355", model.UnitCent, "CNY")
	actual := value(t, "149", model.UnitShare, "")
	dates := equity.Dates{Listing: "2024-06-18"}
	rights := equity.Action{Kind: equity.RightsIssue, Base: base(10), Amount: value(t, "1.5", model.UnitShare, ""), Price: &price, Issued: &actual, Dates: dates}
	placement := equity.Action{Kind: equity.Placement, Amount: value(t, "9000000", model.UnitShare, ""), Price: &price, Dates: dates}
	missing := equity.Action{Kind: equity.BonusShares, Amount: value(t, "2", model.UnitShare, ""), Dates: dates}
	all := plan(t, "rights", "done", "", "2024-06-13T09:00:00Z", equity.Implemented, rights, missing)
	other := plan(t, "issue", "done", "", "2024-06-15T09:00:00Z", equity.Implemented, placement)
	b := book(t, all, other)
	*price.Number = model.DecimalFromInt(0)
	*rights.Base = model.DecimalFromInt(1)
	ctx := context.Background()
	q := equity.EventQuery{ID: stock, Dates: june, AsOf: instant(t, "2024-06-19T10:00:00Z").Time(), By: equity.ListingDate}
	for range 2 {
		r, err := b.Events(ctx, q)
		var problem *equity.PlanError
		if !errors.Is(err, model.ErrPartial) || !errors.Is(err, equity.ErrMissingBase) || !errors.As(err, &problem) ||
			problem.PlanID != "rights" || problem.Kind != equity.BonusShares || len(r.Records) != 3 {
			t.Fatalf("基数缺失的部分结果 %v %v", r, err)
		}
		for _, item := range r.Records {
			e := item.Value
			switch e.Action.Kind {
			case equity.RightsIssue:
				if e.PerShare.Cmp(big.NewRat(3, 20)) != 0 || e.Action.Issued.Number.String() != "149" || e.IssuePrice.Number.String() != "3.55" {
					t.Fatal("不得用认配比例代替实际发行总额", e)
				}
				e.PerShare.SetInt64(0)
				*e.Action.Issued.Number = model.DecimalFromInt(0)
				*e.Action.Base = model.DecimalFromInt(0)
				*e.Action.Price.Number = model.DecimalFromInt(0)
			case equity.Placement:
				if e.PerShare != nil || e.Action.Amount.Number.String() != "9000000" || e.IssuePrice.Number.String() != "3.55" {
					t.Fatal("增发总量", e)
				}
			case equity.BonusShares:
				if e.PerShare != nil || e.Action.Amount.Number.String() != "2" || e.Issue == "" {
					t.Fatal("缺基数处理", e)
				}
			}
		}
	}
	history, err := b.Plans(ctx, equity.PlanQuery{ID: stock, PlanID: "rights", AsOf: q.AsOf})
	if !errors.Is(err, equity.ErrMissingBase) || len(history.Records) != 1 || len(history.Records[0].Value.Actions) != 2 {
		t.Fatal("原方案丢失", err)
	}
	q.Kinds = []equity.Kind{equity.Placement}
	q.By = equity.ExDate
	if r, err := b.Events(ctx, q); err != nil || !r.Empty() {
		t.Fatal("增发上市日被误当除权日", err)
	}
}

func TestIDAndScopeIsolation(t *testing.T) {
	ctx := context.Background()
	cash := equity.Action{Kind: equity.CashDividend, Base: base(1), Amount: value(t, "0.60", model.UnitCurrency, "HKD"), Tax: equity.Net, Dates: equity.Dates{Effective: "2024-06-12"}}
	one := plan(t, "same", "a", "", "2024-06-02T11:00:00Z", equity.Implemented, cash)
	two := plan(t, "same", "a", "", "2024-06-02T11:00:00Z", equity.Cancelled)
	two.ID.Venue = model.VenueBJSE
	b := book(t, two, one)
	q := equity.EventQuery{ID: stock, Dates: june, AsOf: instant(t, "2024-07-01T12:00:00Z").Time()}
	got, err := b.Events(ctx, q)
	if err != nil || len(got.Records) != 1 || got.Records[0].Value.Action.Tax != equity.Net || got.Records[0].Value.Action.Amount.Currency != "HKD" {
		t.Fatal("税后或币种丢失", err)
	}
	q.ID = two.ID
	if r, err := b.Events(ctx, q); err != nil || !r.Empty() {
		t.Fatal("混用了同码不同场所", err)
	}
	q.ID.Venue = model.VenueXSHG
	if _, err := b.Events(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("未知证券", err)
	}
	q.ID.Asset = model.AssetIndex
	if _, err := b.Events(ctx, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("非股票", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := b.Events(ctx, q); !errors.Is(err, context.Canceled) {
		t.Fatal("取消", err)
	}
}

func TestUnconfirmedCreditAndConflict(t *testing.T) {
	ctx := context.Background()
	a := equity.Action{Kind: equity.CashDividend, Base: base(10), Amount: value(t, "2", model.UnitCurrency, "CNY"),
		Tax: equity.Gross, Planned: equity.Dates{Credit: "2024-06-20"}, Dates: equity.Dates{Ex: "2024-06-12"}}
	one := plan(t, "payment", "v1", "", "2024-06-01T09:00:00Z", equity.Implemented, a)
	b := book(t, one)
	q := equity.EventQuery{ID: stock, By: equity.CreditDate, AsOf: instant(t, "2024-06-28T08:00:00Z").Time(),
		Dates: model.DateRange{Start: "2024-06-01", End: "2024-06-19"}}
	if r, err := b.Events(ctx, q); err != nil || !r.Empty() {
		t.Fatalf("后续计划污染更早区间 %v", err)
	}
	q.Dates = june
	if r, err := b.Events(ctx, q); !errors.Is(err, equity.ErrMissingDate) || len(r.Records) > 0 {
		t.Fatalf("计划代派日被当成实际到账 %v", err)
	}
	other := a
	other.Amount = value(t, "5", model.UnitCurrency, "CNY")
	one.Actions = append(one.Actions, other)
	q.By = equity.ExDate
	if r, err := book(t, one).Events(ctx, q); !errors.Is(err, equity.ErrPlanConflict) || len(r.Records) > 0 {
		t.Fatalf("同一版本同种行动冲突 %v", err)
	}
}

func TestCapitalizationPreservesCollectionAndActualShares(t *testing.T) {
	issued := value(t, "101", model.UnitShare, "")
	a := equity.Action{Kind: equity.Capitalization, Base: base(10), Amount: value(t, "4", model.UnitShare, ""), Issued: &issued, Dates: equity.Dates{Ex: "2024-06-06"}}
	p := plan(t, "distribution", "v1", "", "2024-06-01T07:00:00Z", equity.Implemented, a)
	early, late := instant(t, "2024-07-01T13:00:00Z"), instant(t, "2024-07-02T08:00:00Z")
	p.Collected = &late
	dup := p
	dup.Collected = &early
	b := book(t, p, dup)
	cutoff := instant(t, "2024-06-07T08:00:00Z").Time()
	r, err := b.Events(t.Context(), equity.EventQuery{ID: stock, Dates: june, AsOf: cutoff, By: equity.ExDate})
	if err != nil || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
	e := r.Records[0]
	if e.Meta == nil || e.Meta.Collected.String() != early.String() || e.Value.Action.Issued.Number.String() != "101" || e.Value.PerShare.Cmp(big.NewRat(2, 5)) != 0 {
		t.Fatal(e)
	}
	*e.Meta.Collected = late
	plans, err := b.Plans(t.Context(), equity.PlanQuery{ID: stock, AsOf: cutoff, History: true})
	if err != nil || len(plans.Records) != 1 || plans.Records[0].Value.Collected.String() != early.String() {
		t.Fatal(err, plans)
	}
}
