package equity_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestInterruptedBuyback(t *testing.T) {
	first := progress(t, "a", "2024-06-01", 100, "1000")
	second := progress(t, "b", "2024-06-02", 115, "1200")
	third := progress(t, "c", "2024-06-04", 150, "1500")
	final := progress(t, "d", "2024-06-05", 170, "1700")
	withdrawn := equity.Buyback{Trade: equity.Trade{Notice: notice(t, "plan", "b", "2024-06-03")}}
	withdrawn.Version, withdrawn.Replaces, withdrawn.Cutoff, withdrawn.Withdrawn = "v2", "v1", "", true
	for _, stage := range []equity.Stage{"", equity.Postponed, equity.Cancelled} {
		t.Run(string(stage), func(t *testing.T) {
			barrier := withdrawn
			count := 3
			if stage != "" {
				// 统计截止日与独立延期公告同日，二者未给可靠的日内先后。
				barrier.Published = model.Publication{Day: "2024-06-02", Zone: "Asia/Shanghai"}
				barrier.RecordID = "terms"
				barrier.Replaces = ""
				barrier.Withdrawn = false
				barrier.Stage = stage
				count = 4
			}
			book := own(t, equity.OwnershipData{Buybacks: []equity.Buyback{first, second, barrier, third, final}})
			q := ownershipQuery(t)
			q.AsOf = instant(t, "2024-06-03T17:00:00+08:00").Time()
			before, err := book.Buybacks(t.Context(), q)
			if stage == "" && (err != nil || len(before.Records) != 2 || before.Records[1].Value.Change.Shares.Number.String() != "15") {
				t.Fatal("提前使用后发公告", err, before)
			}
			q = ownershipQuery(t)
			r, err := book.Buybacks(t.Context(), q)
			if !errors.Is(err, model.ErrPartial) || !errors.Is(err, equity.ErrBuybackInterrupted) || len(r.Records) != count {
				t.Fatal("中断未保留", err, r)
			}
			c, d := r.Records[count-2].Value, r.Records[count-1].Value
			if c.Base != nil || c.Change != nil || c.Cumulative.Shares.Number.String() != "150" || d.Base.RecordID != "c" || d.Change.Shares.Number.String() != "20" {
				t.Fatal(c, d)
			}
			q.View = equity.NoticeHistory
			history, err := book.Buybacks(t.Context(), q)
			if err != nil || len(history.Records) != 5 || history.Records[2].Value.Withdrawn != (stage == "") {
				t.Fatal(history, err)
			}
		})
	}
}

func TestNoticeCollectedAndWithdrawn(t *testing.T) {
	change := equity.HoldingChange{Trade: equity.Trade{Notice: notice(t, "plan", "holding", "2024-06-03"), Stage: equity.InProgress, Current: &equity.Execution{Shares: quantity(5)}}, Role: "董事", Holder: equity.Holder{ID: "one"}, Direction: equity.Increase}
	change.Collected = instant(t, "2024-06-12T02:00:00Z")
	again := change
	again.Collected = instant(t, "2024-06-06T04:00:00Z")
	withdrawn := equity.HoldingChange{Trade: equity.Trade{Notice: notice(t, "plan", "holding", "2024-06-18")}, Holder: equity.Holder{}}
	withdrawn.Version, withdrawn.Replaces, withdrawn.Cutoff, withdrawn.Withdrawn = "v2", "v1", "", true
	b := own(t, equity.OwnershipData{Holdings: []equity.HoldingChange{change, again, withdrawn}})
	env := gc.Server | gc.Scheduled | gc.Offline
	c := gc.NewClient(gc.WithEnvironment(env))
	if err := b.RegisterHoldingsFor(c, env); err != nil {
		t.Fatal(err)
	}
	q := ownershipQuery(t)
	q.HolderID = "one"
	for _, tc := range []struct {
		asOf      string
		n         int
		collected string
	}{
		{"2024-06-05T10:00:00Z", 1, ""}, {"2024-06-10T10:00:00Z", 1, again.Collected.String()}, {"2024-06-20T10:00:00Z", 0, ""},
	} {
		q.AsOf = instant(t, tc.asOf).Time()
		r, err := gc.Query(t.Context(), c, equity.HoldingEndpoint(), archive, q)
		if err != nil || len(r.Records) != tc.n {
			t.Fatal(tc, r, err)
		}
		if tc.n != 0 && (r.Records[0].Value.Collected.String() != tc.collected || r.Records[0].Value.Role != "董事") {
			t.Fatal(tc, r)
		}
	}
	q.View = equity.NoticeHistory
	history, err := b.Holdings(t.Context(), q)
	if err != nil || len(history.Records) != 2 || !history.Records[1].Value.Withdrawn {
		t.Fatal(history, err)
	}
	withdrawn.Replaces = ""
	if _, err := equity.NewOwnershipBook("archive", equity.OwnershipData{Holdings: []equity.HoldingChange{withdrawn}}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("撤回缺少前版", err)
	}
}
