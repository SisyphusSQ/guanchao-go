package flow_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestSeatProof(t *testing.T) {
	q, b := boards(t)
	v := flow.ReportedSeat{TradingRow: flow.TradingRow{ID: b.Key.ID, Day: b.Key.Period.End}, Name: "机构专用", Kind: flow.Institution, Reason: b.Reason, Side: flow.BuySide,
		Amounts: flow.Amounts{Buy: amount(t, "2.50"), Sell: amount(t, "2")}}
	proof := flow.SeatProof{Key: b.Key, Published: model.Publication{Day: "2000-02-02", Zone: "Asia/Shanghai"}, Expected: flow.Depth{Buy: 1, Sell: 1},
		Fact: "same", Side: flow.BuySide, Rank: 1, Kind: flow.Institution, Anonymous: true}
	bad := proof
	bad.Published.Day = "2000-01-30"
	if _, e := v.BoardInput(bad); !errors.Is(e, model.ErrInvalidTime) {
		t.Fatal(e)
	}
	bad = proof
	bad.Side = flow.SellSide
	if _, e := v.BoardInput(bad); !errors.Is(e, flow.ErrBoardConflict) {
		t.Fatal(e)
	}
	bad = proof
	bad.Fact = ""
	if _, e := v.BoardInput(bad); e == nil {
		t.Fatal("没有原榜身份")
	}
	var rows []flow.BoardInput
	for _, reason := range []string{"原因甲", "原因乙", "多日"} {
		v.Reason = reason
		if reason == "多日" {
			proof.Key.Kind = flow.MultiDayBoard
			proof.Key.Period.Start = "2000-01-27"
		}
		for _, side := range []flow.Side{flow.BuySide, flow.SellSide} {
			v.Side, proof.Side = side, side
			fragment, e := v.BoardInput(proof)
			if e != nil {
				t.Fatal(e)
			}
			rows = append(rows, fragment)
		}
	}
	source, err := flow.NewLeaderSource(demo.Source, 1, series(rows...))
	if err != nil {
		t.Fatal(err)
	}
	env := guanchao.Server | guanchao.Scheduled | guanchao.Offline
	old := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := source.Register(old); err != nil {
		t.Fatal(err)
	}
	if _, err := flow.QuerySeats(t.Context(), old, demo, b.Key.ID, q); err == nil {
		t.Fatal("旧路径不能扩展到服务器")
	}
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := source.RegisterFor(c, env); err != nil {
		t.Fatal(err)
	}
	early, err := flow.QuerySeats(t.Context(), c, demo, b.Key.ID, q)
	if err != nil || !early.Result.Empty() {
		t.Fatal(err, early)
	}
	q.AsOf = time.Date(2000, 2, 2, 1, 0, 0, 0, time.UTC)
	if _, err := flow.QuerySeats(t.Context(), c, demo, b.Key.ID, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 1)
	late, err := flow.QueryLeaders(t.Context(), c, demo, q)
	if err != nil || len(late.Result.Records) != 2 || len(late.Totals) != 2 {
		t.Fatal(err, late)
	}
	for _, total := range late.Totals {
		if total.Events != 1 || total.Seats != 1 {
			t.Fatal(total)
		}
		expect(t, total.Net, 5000)
	}
}
