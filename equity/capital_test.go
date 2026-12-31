package equity_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func counts(t *testing.T, total, circulating, restricted string, unit model.Unit) equity.ShareCounts {
	t.Helper()
	v := func(s string) model.Value { return value(t, s, unit, "") }
	return equity.ShareCounts{Total: v(total), ClassTotal: v(total), Circulating: v(circulating), Restricted: v(restricted)}
}

func capitalChange(t *testing.T, name string, mode equity.CapitalMode, date model.Date, c equity.ShareCounts) equity.CapitalChange {
	t.Helper()
	return equity.CapitalChange{
		Disclosure: plan(t, name, "v1", "", "2024-06-01T17:00:00+08:00", equity.Implemented).Disclosure,
		Class:      equity.AShare, Scope: equity.Unrestricted, Mode: mode, Effective: date, Reason: name, ShareCounts: c,
	}
}

func capitalBook(t *testing.T, changes []equity.CapitalChange, unlocks ...equity.Unlock) *equity.CapitalBook {
	t.Helper()
	b, err := equity.NewCapitalBook("own-capital", changes, unlocks)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func shareQuery(t *testing.T, day model.Date) equity.ShareQuery {
	t.Helper()
	return equity.ShareQuery{ID: stock, Class: equity.AShare, Scope: equity.Unrestricted, Date: day, AsOf: instant(t, "2024-06-30T15:00:00+08:00").Time()}
}

func TestCapitalRollForward(t *testing.T) {
	before := capitalChange(t, "start", equity.Snapshot, "2024-06-03", counts(t, "100000", "80000", "20000", model.UnitShare))
	placed := capitalChange(t, "placement", equity.Delta, "2024-06-04", counts(t, "1.2300", "0", "1.23", model.UnitTenThousandShares))
	reprint := placed
	reprint.Version, reprint.Replaces = "reprint", "v1"
	reprint.Published = model.Publication{Day: "2024-06-05", Zone: "Asia/Shanghai"}
	// 解禁 10000 股，但只有 7500 股净转为无限售条件股份。
	release := capitalChange(t, "tranche", equity.Delta, "2024-06-06", counts(t, "0", "7500", "-7500", model.UnitShare))
	executed := unlock(t, "tranche", "done", "", "2024-06-07", equity.Implemented, "", "2024-06-06", "10000")
	after := capitalChange(t, "balance", equity.Snapshot, "2024-06-06", counts(t, "112300", "87500", "24800", model.UnitShare))
	b := capitalBook(t, []equity.CapitalChange{after, placed, before, release, placed, reprint}, executed, executed)
	*placed.Total.Number = model.DecimalFromInt(0)
	client := guanchao.NewClient()
	if err := b.RegisterShares(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "own-capital", Method: model.MethodCustom}
	for _, tc := range []struct {
		date                 model.Date
		total, float, locked string
	}{
		{"2024-06-03", "100000", "80000", "20000"},
		{"2024-06-04", "112300", "80000", "32300"},
		{"2024-06-05", "112300", "80000", "32300"},
		{"2024-06-06", "112300", "87500", "24800"},
		{"2024-06-07", "112300", "87500", "24800"},
	} {
		q := shareQuery(t, tc.date)
		got, err := guanchao.Query(context.Background(), client, equity.ShareEndpoint(), sel, q)
		if err != nil || len(got.Records) != 1 || got.Meta.Coverage.Dates.Start != tc.date {
			t.Fatal(got, err)
		}
		s := got.Records[0].Value
		if s.Date != tc.date || s.Total.Number.String() != tc.total || s.ClassTotal.Number.String() != tc.total || s.Circulating.Number.String() != tc.float || s.Restricted.Number.String() != tc.locked || s.Total.Unit != model.UnitShare {
			t.Fatalf("变动前后 %s %v", tc.date, s)
		}
		if _, err := json.Marshal(got); err != nil {
			t.Fatal(err)
		}
		if tc.date == "2024-06-04" {
			e := s.Evidence[1]
			if e.Version != "reprint" || e.Total.Unit != model.UnitTenThousandShares || e.Total.Number.String() != "1.2300" || s.Effective != tc.date {
				t.Fatal("原始单位或版本遗失", e)
			}
			*e.Total.Number = model.DecimalFromInt(0)
			*s.Total.Number = model.DecimalFromInt(0)
		}
		if tc.date == "2024-06-06" && (len(s.Evidence) != 2 || s.Evidence[0].Mode != equity.Snapshot || s.Evidence[1].PlanID != "tranche") {
			t.Fatal("同日快照需保留已含的变动依据", s)
		}
	}
}

func TestCapitalRevisionsAndGaps(t *testing.T) {
	ctx := context.Background()
	first := capitalChange(t, "base", equity.Snapshot, "2024-06-03", counts(t, "100", "90", "10", model.UnitShare))
	delta := capitalChange(t, "issue", equity.Delta, "2024-06-04", counts(t, "40", "0", "40", model.UnitShare))
	correction := capitalChange(t, "issue", equity.Delta, "2024-06-05", counts(t, "35", "0", "35", model.UnitShare))
	correction.Version, correction.Replaces = "fixed", "v1"
	correction.Published = model.Publication{Day: "2024-06-06", Zone: "Asia/Shanghai"}
	remove := correction
	remove.Version, remove.Replaces, remove.Mode = "stop", "fixed", equity.Withdrawn
	remove.Published = model.Publication{Day: "2024-06-08", Zone: "Asia/Shanghai"}
	b := capitalBook(t, []equity.CapitalChange{remove, first, delta, correction})
	q := shareQuery(t, "2024-06-04")
	q.AsOf = instant(t, "2024-06-05T15:00:00+08:00").Time()
	old, err := capitalBook(t, []equity.CapitalChange{first, delta}).Shares(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	got, err := b.Shares(ctx, q)
	if err != nil || !reflect.DeepEqual(old, got) || got.Records[0].Value.Total.Number.String() != "140" {
		t.Fatal("未来更正影响早期余额", got, err)
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 1)
	if got, err := b.Shares(ctx, q); !errors.Is(err, model.ErrTimeUncertain) || len(got.Records) != 0 {
		t.Fatal("同日未知修订", got, err)
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 1)
	if got, err := b.Shares(ctx, q); err != nil || got.Records[0].Value.Total.Number.String() != "100" {
		t.Fatal("变更日提前", got, err)
	}
	q.Date = "2024-06-05"
	if got, err := b.Shares(ctx, q); err != nil || got.Records[0].Value.Total.Number.String() != "135" {
		t.Fatal("更正后", got, err)
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 2)
	if got, err := b.Shares(ctx, q); err != nil || got.Records[0].Value.Total.Number.String() != "100" {
		t.Fatal("撤回后", got, err)
	}

	for _, day := range []model.Date{"2024-05-31", "2024-06-02"} {
		if got, err := b.Shares(ctx, shareQuery(t, day)); !errors.Is(err, model.ErrNotCovered) || len(got.Records) > 0 {
			t.Fatal("向历史回填", err)
		}
	}
	first.Through = "2024-06-04"
	if _, err := capitalBook(t, []equity.CapitalChange{first, delta}).Shares(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("越过覆盖末日", err)
	}
	if _, err := capitalBook(t, []equity.CapitalChange{delta}).Shares(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("净变动不能充当快照", err)
	}
}

func TestCapitalUnitsAndScope(t *testing.T) {
	ctx := context.Background()
	q := shareQuery(t, "2024-06-04")
	first := capitalChange(t, "start", equity.Snapshot, q.Date, counts(t, "1000", "900", "100", model.UnitShare))
	second := capitalChange(t, "second", equity.Snapshot, q.Date, counts(t, "1000", "850", "150", model.UnitShare))
	if _, err := capitalBook(t, []equity.CapitalChange{first, second}).Shares(ctx, q); !errors.Is(err, equity.ErrShareBalance) {
		t.Fatal("同日冲突", err)
	}
	second.Scope = equity.FreeFloat
	second.Total = value(t, "1100", model.UnitShare, "")
	second.Circulating = value(t, "800", model.UnitShare, "")
	b := capitalBook(t, []equity.CapitalChange{first, second})
	q.Scope = equity.FreeFloat
	s, err := b.Shares(ctx, q)
	if err != nil || s.Records[0].Value.Circulating.Number.String() != "800" || s.Records[0].Value.ClassTotal.Number.String() != "1000" || s.Records[0].Value.Total.Number.String() != "1100" {
		t.Fatal("跨口径", s, err)
	}
	q.Class = equity.BShare
	if _, err := b.Shares(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("跨类别", err)
	}
	q.Class, q.Scope = equity.AShare, equity.Unrestricted
	second.Scope = equity.Unrestricted
	if _, err := capitalBook(t, []equity.CapitalChange{second}).Shares(ctx, q); !errors.Is(err, equity.ErrShareBalance) {
		t.Fatal("无限售未勾稽", err)
	}
	first.Total = value(t, "1", model.UnitTenThousand, "CNY")
	if _, err := equity.NewCapitalBook("my-book", []equity.CapitalChange{first}, nil); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal("万元混为万股", err)
	}
	first.Total = value(t, "0.10001", model.UnitTenThousandShares, "")
	if _, err := capitalBook(t, []equity.CapitalChange{first}).Shares(ctx, q); !errors.Is(err, model.ErrInexact) {
		t.Fatal("小数股数取整", err)
	}
	first.Total = value(t, "", model.UnitShare, "")
	if _, err := capitalBook(t, []equity.CapitalChange{first}).Shares(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("缺总股本当零", err)
	}
}

func unlock(t *testing.T, name, version, replaces string, day model.Date, stage equity.Stage, planned, actual model.Date, n string) equity.Unlock {
	t.Helper()
	return equity.Unlock{
		Disclosure: equity.Disclosure{ID: stock, PlanID: name, Version: version, Replaces: replaces, Reference: name + "-" + version, Published: model.Publication{Day: day, Zone: "Asia/Shanghai"}},
		Class:      equity.AShare, Stage: stage, Planned: planned, Actual: actual, Amount: value(t, n, model.UnitShare, ""), Category: "定增",
	}
}

func TestUnlockViews(t *testing.T) {
	ctx := context.Background()
	start := unlock(t, "one", "proposal", "", "2024-05-20", equity.Proposed, "2024-06-05", "", "12000")
	postponed := unlock(t, "one", "later", "proposal", "2024-06-02", equity.Postponed, "2024-06-10", "", "12000")
	postponed.RestrictionEnd = "2024-06-08"
	done := unlock(t, "one", "done", "later", "2024-06-11", equity.Implemented, "2024-06-10", "2024-06-10", "11000")
	reprint := unlock(t, "one", "again", "done", "2024-06-12", equity.Implemented, "2024-06-10", "2024-06-10", "11000")
	other := unlock(t, "two", "done", "", "2024-06-10", equity.Implemented, "", "2024-06-10", "0")
	other.Amount = value(t, "0.0015", model.UnitTenThousandShares, "")
	candidate := unlock(t, "three", "proposal", "", "2024-05-15", equity.Proposed, "2024-06-05", "", "2000")
	frozen := unlock(t, "three", "later", "proposal", "2024-06-02", equity.Postponed, "", "", "2000")
	cancelled := unlock(t, "three", "stop", "later", "2024-06-09", equity.Cancelled, "", "", "")
	b := capitalBook(t, nil, reprint, other, start, postponed, done, done, cancelled, frozen, candidate)
	client := guanchao.NewClient()
	if err := b.RegisterUnlocks(client); err != nil {
		t.Fatal(err)
	}
	query := func(view equity.UnlockView, day string) model.Result[equity.UnlockDay] {
		t.Helper()
		q := equity.UnlockQuery{ID: stock, Class: equity.AShare, Dates: june, View: view, AsOf: instant(t, "2024-06-"+day+"T15:00:00+08:00").Time()}
		r, err := guanchao.Query(ctx, client, equity.UnlockEndpoint(), guanchao.Selection{Source: "own-capital", Method: model.MethodCustom}, q)
		if err != nil {
			t.Fatalf("%s %s %v", view, day, err)
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, tc := range []struct {
		view  equity.UnlockView
		day   string
		date  model.Date
		n     string
		stage equity.Stage
	}{
		{equity.CurrentSchedule, "01", "2024-06-05", "14000", equity.Proposed},
		{equity.CurrentSchedule, "03", "2024-06-10", "12000", equity.Postponed},
		{equity.InitialSchedule, "13", "2024-06-05", "14000", equity.Proposed},
		{equity.ActualUnlocks, "13", "2024-06-10", "11015", equity.Implemented},
	} {
		got := query(tc.view, tc.day)
		if len(got.Records) != 1 {
			t.Fatal(got)
		}
		d := got.Records[0].Value
		if d.Date != tc.date || d.Amount.Number.String() != tc.n || d.Stage != tc.stage || d.Amount.Unit != model.UnitShare {
			t.Fatal(d)
		}
		if d.Stage == equity.Implemented && (len(d.Items) != 2 || d.Items[1].Amount.Unit != model.UnitTenThousandShares || d.Items[0].Version != "again") {
			t.Fatal("重复公告或原始单位丢失", d)
		}
	}
	for _, day := range []string{"04", "05", "06", "07", "08"} {
		if got := query(equity.ActualUnlocks, day); !got.Empty() {
			t.Fatalf("%s 解禁提前", day)
		}
	}
	if got := query(equity.CurrentSchedule, "13"); !got.Empty() {
		t.Fatal("取消执行后仍有计划", got)
	}
	history := query(equity.UnlockHistory, "13")
	if len(history.Records) != 5 || history.Records[0].Value.Amount != nil || len(history.Records[0].Value.Items) != 2 ||
		history.Records[0].Value.Items[0].RestrictionEnd != "2024-06-08" || history.Records[1].Value.Stage != equity.Cancelled {
		t.Fatal("按披露日保留延期和取消", history)
	}
}

func TestUnlockNeedsNetChange(t *testing.T) {
	ctx := context.Background()
	first := capitalChange(t, "base", equity.Snapshot, "2024-06-01", counts(t, "100000", "80000", "20000", model.UnitShare))
	actual := unlock(t, "tranche", "done", "", "2024-06-07", equity.Implemented, "", "2024-06-06", "10000")
	q := shareQuery(t, "2024-06-06")
	if got, err := capitalBook(t, []equity.CapitalChange{first}, actual).Shares(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(got.Records) > 0 {
		t.Fatal("只有实际解禁量不可推测流通余额", got, err)
	}
	delta := capitalChange(t, "tranche", equity.Delta, "2024-06-06", counts(t, "0", "7500", "-7500", model.UnitShare))
	b := capitalBook(t, []equity.CapitalChange{first, delta}, actual)
	if got, err := b.Shares(ctx, q); err != nil || got.Records[0].Value.Circulating.Number.String() != "87500" {
		t.Fatal("解禁总量冒充流通净增量", got, err)
	}
	bad := unlock(t, "missing", "done", "", "2024-06-08", equity.Implemented, "", "2024-06-08", "")
	q2 := equity.UnlockQuery{ID: stock, Class: equity.AShare, Dates: june, AsOf: q.AsOf, View: equity.ActualUnlocks}
	r, err := capitalBook(t, nil, bad, actual).Unlocks(ctx, q2)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 || r.Records[0].Value.Amount.Number.String() != "10000" {
		t.Fatal("缺量不能记零或吞掉其他批次", r, err)
	}
	early := actual
	early.Actual = "2024-06-11"
	if _, err := equity.NewCapitalBook("own-capital", nil, []equity.Unlock{early}); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal("把尚未发生的计划当实际执行", err)
	}
}

func TestCapitalUnrelatedDisclosures(t *testing.T) {
	anchor := capitalChange(t, "anchor", equity.Snapshot, "2024-06-04", counts(t, "100", "90", "10", model.UnitShare))
	stale := capitalChange(t, "prior", equity.Delta, "2024-06-03", counts(t, "10", "0", "10", model.UnitShare))
	later := capitalChange(t, "later", equity.Delta, "2024-06-11", counts(t, "25", "0", "25", model.UnitShare))
	freshPlan := unlock(t, "future", "plan", "", "2024-06-10", equity.Proposed, "2024-06-12", "", "10")
	stale.Published, later.Published = freshPlan.Published, freshPlan.Published
	b := capitalBook(t, []equity.CapitalChange{stale, anchor, later}, freshPlan)
	q := shareQuery(t, "2024-06-10")
	q.AsOf = instant(t, "2024-06-10T10:00:00+08:00").Time()
	r, err := b.Shares(context.Background(), q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Total.Number.String() != "100" {
		t.Fatal("旧快照以前、未来日期及单纯计划的披露不确定性影响当前股本", r, err)
	}
	q.Date = "2024-06-03"
	if _, err := b.Shares(context.Background(), q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("涉及当日变动的未知发布时间被忽略", err)
	}
}

func TestCapitalEnvironment(t *testing.T) {
	balance := capitalChange(t, "snapshot", equity.Snapshot, "2024-06-03", counts(t, "100000", "80000", "20000", model.UnitShare))
	proposal := unlock(t, "block", "proposal", "", "2024-05-20", equity.Proposed, "2024-06-05", "", "10000")
	book := capitalBook(t, []equity.CapitalChange{balance}, proposal)
	const env = guanchao.Server | guanchao.Scheduled
	source := guanchao.Selection{Source: "own-capital", Method: model.MethodCustom}
	shares := shareQuery(t, "2024-06-05")
	events := equity.UnlockQuery{ID: stock, Class: equity.AShare, Dates: june, View: equity.CurrentSchedule, AsOf: shares.AsOf}
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := book.RegisterSharesFor(c, env); err != nil {
		t.Fatal(err)
	}
	r, err := guanchao.Query(t.Context(), c, equity.ShareEndpoint(), source, shares)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Circulating.Number.String() != "80000" {
		t.Fatalf("计划未生效时的流通股本 %v %v", r, err)
	}
	if err := guanchao.Check(c, equity.UnlockEndpoint(), source, events); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("未注册解禁 %v", err)
	}
	if err := book.RegisterUnlocksFor(c, env); err != nil {
		t.Fatal(err)
	}
	u, err := guanchao.Query(t.Context(), c, equity.UnlockEndpoint(), source, events)
	if err != nil || len(u.Records) != 1 || u.Records[0].Value.Date != proposal.Planned {
		t.Fatalf("解禁计划 %v %v", u, err)
	}
	restricted := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := book.RegisterShares(restricted); err != nil {
		t.Fatal(err)
	}
	if err := book.RegisterUnlocksFor(restricted, guanchao.Server); err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(restricted, equity.ShareEndpoint(), source, shares); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("仅本机 %v", err)
	}
	if err := guanchao.Check(restricted, equity.UnlockEndpoint(), source, events); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("仅服务器 %v", err)
	}
}
