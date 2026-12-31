package security_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// 合成的两版完整目录。摘牌后新版中不再出现 A。
func pool(t *testing.T, h *security.Halts) *security.Universe {
	t.Helper()
	old := sample(sz, "A", "000077")
	old.Entries[0].Board = "甲板"
	old.Dates.End = "2024-03-06"
	removed := security.Snapshot{Scope: sz, Dates: model.DateRange{Start: "2024-03-07", End: "2024-03-08"},
		Complete: true, Published: model.Publication{Day: "2024-03-06", Zone: "Asia/Shanghai"}}
	u, err := security.NewUniverse("pool", directory(t, []security.Snapshot{removed, old}, sz, bj), h)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestUniverseReplay(t *testing.T) {
	ctx := context.Background()
	u := pool(t, halts(t,
		period("clear", security.Halt{Status: security.NoHalt}, "2024-02-29", "2024-02-29"),
		period("pause", security.Halt{Status: security.Halted, Reason: "事项核实"}, "2024-03-01", "2024-03-01")))
	client := guanchao.NewClient()
	if err := u.Register(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "pool", Method: model.MethodCompute}
	q := security.UniverseQuery{Market: "CN", AsOf: moment(t, "2024-03-09T10:00:00").Time(), Day: "2024-02-29"}
	all, err := guanchao.Query(ctx, client, security.UniverseEndpoint(), sel, q)
	if !errors.Is(err, model.ErrPartial) || len(all.Records) != 1 || all.Failures[0].Object != "BJSE.stock" {
		t.Fatalf("场所缺口: %v", err)
	}
	q.Venue = sz.Venue
	for _, tc := range []struct {
		day              model.Date
		warning          bool
		boards           []string
		listed, tradable security.Membership
		reason           string
	}{
		{"2024-02-29", false, nil, security.Included, security.Included, "no_halt"},
		{"2024-02-29", true, nil, security.Included, security.Excluded, "filter.warning"},
		{"2024-02-29", false, []string{"乙板"}, security.Included, security.Excluded, "filter.board"},
		{"2024-03-01", false, nil, security.Included, security.Excluded, "halted"},
		{"2024-03-03", false, nil, security.Included, security.Excluded, "market_closed"},
		{"2024-03-04", false, nil, security.Included, security.Undetermined, "halt"},
		{"2024-03-07", false, nil, security.Excluded, security.Excluded, "delisted"},
		{"2024-02-29", false, []string{"甲板"}, security.Included, security.Included, "no_halt"},
	} {
		q.Day, q.ExcludeWarnings, q.Boards = tc.day, tc.warning, tc.boards
		r, err := u.Lookup(ctx, q)
		if len(r.Records) != 1 || tc.tradable != security.Undetermined && err != nil || tc.tradable == security.Undetermined && (!errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered)) {
			t.Fatalf("%s: %v", tc.day, err)
		}
		m := r.Records[0].Value
		if m.ID != "A" || m.Listed.Status != tc.listed || m.Tradable.Status != tc.tradable || m.Tradable.Reason != tc.reason || (m.Instrument == nil) != (tc.listed == security.Excluded) {
			t.Errorf("%s: %+v", tc.day, m)
		}
	}
}

func TestUniverseIntradayAndMissingDirectory(t *testing.T) {
	start, end := moment(t, "2024-03-01T09:55:17"), moment(t, "2024-03-01T10:05:17")
	h := halts(t, period("pause", security.Halt{Status: security.Halted, Reason: "暂停", Interval: &model.TimeRange{Start: start.Time(), End: end.Time()}, Actual: &security.Resumption{Day: "2024-03-01", At: end}}, "2024-03-01", "2024-03-01"))
	u := pool(t, h)
	q := security.UniverseQuery{Market: "CN", Venue: sz.Venue, Day: "2024-03-01", AsOf: moment(t, "2024-03-01T15:00:00").Time()}
	ctx := context.Background()
	r, err := u.Lookup(ctx, q)
	if !errors.Is(err, model.ErrPartial) || r.Records[0].Value.Tradable.Status != security.Undetermined {
		t.Fatalf("盘中暂停不能代表整日: %v", err)
	}
	for at, want := range map[*model.Instant]security.Membership{start: security.Excluded, end: security.Included} {
		q.At = at.Time()
		r, err := u.Lookup(ctx, q)
		if err != nil || r.Records[0].Value.Tradable.Status != want {
			t.Fatalf("时刻查询: %v", err)
		}
	}
	missing, err := security.NewUniverse("empty", directory(t, nil, sz), h)
	if err != nil {
		t.Fatal(err)
	}
	q.At = end.Time()
	r, err = missing.Lookup(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 || r.Records[0].Value.Tradable.Reason != "directory" || r.Records[0].Value.Instrument != nil {
		t.Fatalf("缺名录不能补身份: %v", err)
	}
}
