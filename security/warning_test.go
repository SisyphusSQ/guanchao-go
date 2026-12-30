package security_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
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
