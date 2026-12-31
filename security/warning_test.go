package security_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func warning(key string, category security.Risk, action security.WarningAction, ground string, from, to model.Date) security.Period[security.Warning] {
	collected, _ := model.ParseInstant("2024-02-25T10:00:00+08:00")
	p := period(key, security.Warning{
		ID: "one", Instrument: model.InstrumentID{Market: sz.Market, Venue: sz.Venue, Asset: sz.Asset, Code: "000088"},
		Category: category, Action: action, Ground: ground, Reported: "示例状态", Collected: collected,
	}, from, to)
	p.Reference = "sample." + key
	return p
}

func warningAt(t *testing.T, b *security.WarningBook, day model.Date, asOf time.Time, want error) security.WarningState {
	t.Helper()
	r, err := b.Lookup(t.Context(), security.HistoryQuery{Scope: sz, ID: "one", Day: day, AsOf: asOf})
	if !errors.Is(err, want) || r.Validate() != nil || len(r.Records) != 1 {
		t.Fatalf("%s 期望 %v，得到 %v %+v", day, want, err, r)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	return r.Records[0].Value
}

func TestIndependentWarnings(t *testing.T) {
	a, d := security.OtherWarning, security.DelistingWarning
	rows := []security.Period[security.Warning]{
		warning("a0", a, security.WarningAbsent, "", "2024-02-01", "2024-02-01"),
		warning("a1", a, security.WarningApplied, "audit", "2024-02-02", "2024-02-03"),
		warning("a2", a, security.WarningContinued, "offense", "2024-02-03", "2024-02-04"),
		warning("a3", a, security.WarningRemoved, "audit", "2024-02-04", "2024-02-04"),
		warning("a4", a, security.WarningRemoved, "offense", "2024-02-05", "2024-02-05"),
		warning("a5", a, security.WarningCleared, "", "2024-02-06", "2024-02-07"),
		warning("d0", d, security.WarningAbsent, "", "2024-02-01", "2024-02-02"),
		warning("d1", d, security.WarningApplied, "net-assets", "2024-02-03", "2024-02-06"),
		warning("d2", d, security.WarningCleared, "", "2024-02-07", "2024-02-07"),
	}
	b, err := security.NewWarningBook("sample", rows)
	if err != nil {
		t.Fatal(err)
	}
	rows[0].Value.Action = security.WarningApplied
	for _, tc := range []struct {
		day          model.Date
		want         security.Risk
		active, past int
	}{
		{"2024-02-01", security.NoWarning, 2, 0},
		{"2024-02-02", security.OtherWarning, 2, 1},
		{"2024-02-03", security.BothWarnings, 3, 2},
		{"2024-02-04", security.BothWarnings, 3, 3},
		{"2024-02-06", security.DelistingWarning, 2, 6},
		{"2024-02-07", security.NoWarning, 2, 7},
	} {
		v := warningAt(t, b, tc.day, cutoff, nil)
		if v.Risk != tc.want || len(v.Current) != tc.active || len(v.Past) != tc.past || v.Zone != "Asia/Shanghai" {
			t.Fatal(tc.day, v)
		}
	}
	v := warningAt(t, b, "2024-02-05", cutoff, model.ErrPartial)
	if v.Delisting == nil || !*v.Delisting || v.Other != nil || v.Risk != "" {
		t.Fatal("撤销一个事项不能证明整类没有警示", v)
	}
	v = warningAt(t, b, "2024-02-08", cutoff, model.ErrNotCovered)
	if v.Risk != "" || v.Other != nil || v.Delisting != nil || len(v.Past) != len(rows) || len(v.Current) != 0 {
		t.Fatal(v)
	}
}

func TestWarningRevisionAndIdentity(t *testing.T) {
	a := warning("a", security.OtherWarning, security.WarningApplied, "", "2024-02-01", "2024-02-05")
	d := warning("d", security.DelistingWarning, security.WarningAbsent, "", "2024-02-01", "2024-02-05")
	revision := a
	revision.Revised = &model.Publication{Day: "2024-02-22", Zone: "Asia/Shanghai"}
	revision.Dates.Start = "2024-02-03"
	b, err := security.NewWarningBook("sample", []security.Period[security.Warning]{revision, d, a})
	if err != nil {
		t.Fatal(err)
	}
	when := func(day int) time.Time { return time.Date(2024, 2, day, 1, 0, 0, 0, time.UTC) }
	if v := warningAt(t, b, "2024-02-02", when(21), nil); v.Risk != security.OtherWarning {
		t.Fatal(v)
	}
	if v := warningAt(t, b, "2024-02-02", when(22), model.ErrTimeUncertain); v.Other != nil || v.Delisting == nil {
		t.Fatal(v)
	}
	if v := warningAt(t, b, "2024-02-02", when(23), model.ErrPartial); v.Other != nil || len(v.Current) != 1 {
		t.Fatal(v)
	}
	d.Value.Instrument.Code = "000099"
	b, err = security.NewWarningBook("sample", []security.Period[security.Warning]{d, a})
	if err != nil {
		t.Fatal(err)
	}
	if v := warningAt(t, b, "2024-02-02", cutoff, security.ErrHistoryConflict); v.Risk != "" || v.Other != nil || v.Delisting != nil {
		t.Fatal(v)
	}
}

func TestWarningEvidence(t *testing.T) {
	a := warning("a", security.OtherWarning, security.WarningApplied, "audit", "2024-02-25", "2024-02-25")
	for _, v := range []security.Warning{
		{Category: security.OtherWarning, Action: security.WarningRemoved},
		{Category: security.BothWarnings, Action: security.WarningApplied},
		{Category: security.OtherWarning, Action: security.WarningCleared, Ground: "one"},
	} {
		bad := a
		bad.Value.Action, bad.Value.Category, bad.Value.Ground = v.Action, v.Category, v.Ground
		if _, err := security.NewWarningBook("sample", []security.Period[security.Warning]{bad}); !errors.Is(err, model.ErrData) {
			t.Fatal(v, err)
		}
	}
	other := a
	other.Key = "removed"
	other.Value.Action = security.WarningRemoved
	b, err := security.NewWarningBook("sample", []security.Period[security.Warning]{a, other})
	if err != nil {
		t.Fatal(err)
	}
	if v := warningAt(t, b, "2024-02-25", cutoff, security.ErrHistoryConflict); v.Other != nil {
		t.Fatal(v)
	}
	q := security.HistoryQuery{Scope: sz, ID: "one", Day: "2024-02-25", AsOf: time.Date(2024, 2, 23, 1, 0, 0, 0, time.UTC)}
	if r, err := b.Lookup(t.Context(), q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) > 0 {
		t.Fatal("已公布但尚未生效", r, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.Lookup(ctx, q); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestWarningRepeatedReceipt(t *testing.T) {
	const day model.Date = "2024-02-21"
	base := warning("audit", security.OtherWarning, security.WarningApplied, "audit", day, day)
	other := warning("none", security.DelistingWarning, security.WarningAbsent, "", day, day)
	for _, precision := range []string{"day", "instant"} {
		t.Run(precision, func(t *testing.T) {
			first := base
			if precision == "instant" {
				first.Published = model.Publication{At: moment(t, "2024-02-20T15:30:00")}
			}
			later := first
			later.Value.Collected = *moment(t, "2024-02-26T09:00:00")
			book, err := security.NewWarningBook("sample", []security.Period[security.Warning]{later, other, first})
			if err != nil {
				t.Fatal(err)
			}
			r, err := book.Lookup(t.Context(), security.HistoryQuery{Scope: sz, ID: "one", Day: day, AsOf: cutoff})
			if err != nil {
				t.Fatalf("同一公告重复取得，时间未定=%t 版本冲突=%t 历史冲突=%t，得到 %v", errors.Is(err, model.ErrTimeUncertain), errors.Is(err, model.ErrVersionConflict), errors.Is(err, security.ErrHistoryConflict), err)
			}
			if len(r.Records) != 1 {
				t.Fatal("缺少警示记录")
			}
			v := r.Records[0].Value
			if v.Risk != security.OtherWarning || len(v.Current) != 2 {
				t.Fatal("重复取得不应增加事项", v)
			}
			for _, event := range v.Current {
				if event.Key == first.Key && event.Value.Collected != first.Value.Collected {
					t.Fatal("没有保留最早取得时刻", event)
				}
			}
		})
	}
}

func TestWarningReceiptDoesNotMergeDifferentEvidence(t *testing.T) {
	const day model.Date = "2024-02-21"
	base := warning("audit", security.OtherWarning, security.WarningApplied, "audit", day, day)
	base.Published = model.Publication{At: moment(t, "2024-02-20T15:30:00")}
	other := warning("none", security.DelistingWarning, security.WarningAbsent, "", day, day)
	check := func(extra security.Period[security.Warning], want error) security.WarningState {
		t.Helper()
		book, err := security.NewWarningBook("sample", []security.Period[security.Warning]{base, other, extra})
		if err != nil {
			t.Fatal(err)
		}
		return warningAt(t, book, day, cutoff, want)
	}
	variant := base
	variant.Value.Collected = *moment(t, "2024-02-26T09:00:00")
	variant.Key = "second"
	if v := check(variant, nil); len(v.Current) != 3 {
		t.Fatal("不同事件须分别保留", v)
	}
	variant.Key = base.Key
	variant.Reference = "sample.other"
	if v := check(variant, security.ErrHistoryConflict); v.Other != nil || v.Delisting == nil {
		t.Fatal("同一时刻不同依据应保留冲突及另一类警示", v)
	}
	variant.Reference = base.Reference
	variant.Value.Reported = "另外一份原报"
	check(variant, model.ErrVersionConflict)
}

func TestWarningEnvironments(t *testing.T) {
	const env = guanchao.Server | guanchao.Scheduled
	const day model.Date = "2024-02-21"
	book, err := security.NewWarningBook("sample-history", []security.Period[security.Warning]{
		warning("audit", security.OtherWarning, security.WarningApplied, "audit", day, day),
		warning("none", security.DelistingWarning, security.WarningAbsent, "", day, day),
	})
	if err != nil {
		t.Fatal(err)
	}
	combined := history(t, security.Timeline{Scope: sz, ID: "one", Risks: []security.Period[security.Risk]{
		period("record", security.OtherWarning, day, day),
	}})
	q := security.HistoryQuery{Scope: sz, ID: "one", Day: day, AsOf: cutoff}
	events := guanchao.Selection{Source: "sample-history", Method: model.MethodCompute}
	risk := guanchao.Selection{Source: "sample-history", Method: model.MethodCustom}
	local := guanchao.NewClient()
	if err := book.Register(local); err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(local, security.WarningEndpoint(), events, q); err != nil {
		t.Fatal(err)
	}
	for _, allowed := range []guanchao.Environment{guanchao.Local, guanchao.Server, guanchao.Scheduled} {
		client := guanchao.NewClient(guanchao.WithEnvironment(env))
		if err := combined.RegisterRiskFor(client, env); err != nil {
			t.Fatal(err)
		}
		if err := book.RegisterFor(client, allowed); err != nil {
			t.Fatal(err)
		}
		if err := guanchao.Check(client, security.WarningEndpoint(), events, q); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal("组合风险权限不放开原报事项", allowed, err)
		}
	}
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := book.RegisterFor(client, env); err != nil {
		t.Fatal(err)
	}
	if err := combined.RegisterRisk(client); err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(client, security.RiskEndpoint(), risk, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("原报事项权限不能借给组合风险", err)
	}
	other := q
	other.Scope.Venue = model.VenueBJSE
	if err := guanchao.Check(client, security.WarningEndpoint(), events, other); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("没有北市资料，不能声明覆盖", err)
	}
	r, err := guanchao.Query(t.Context(), client, security.WarningEndpoint(), events, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Risk != security.OtherWarning || len(r.Records[0].Value.Current) != 2 {
		t.Fatal("同一输入的两项警示依据", r, err)
	}
	q.Day = "2024-02-22"
	r, err = guanchao.Query(t.Context(), client, security.WarningEndpoint(), events, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 ||
		r.Records[0].Value.Risk != "" || len(r.Records[0].Value.Past) != 2 {
		t.Fatal("次日无直接依据，只保留已结束事项", err)
	}
}
