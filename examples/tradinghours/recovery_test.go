package main

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	sub "github.com/SisyphusSQ/guanchao-go/v2/subscription"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

// 在虚拟时钟里让同一消费者经过午休和日切。回执关闭中断窗口，但不补齐期间的消息。
func TestRecoverAcrossSessions(t *testing.T) {
	synctest.Test(t, recoverAcrossSessions)
}

func recoverAcrossSessions(t *testing.T) {
	q := request(true, false, true)
	q.Source = "controlled.alerts"
	var routes []sub.Path
	for _, id := range q.IDs {
		routes = append(routes, sub.Path{Source: q.Source, Topic: q.Topic, Market: id.Market, Venue: id.Venue, Asset: id.Asset, Environments: q.Environment})
	}
	a, err := newAudit(q.IDs)
	if err != nil {
		t.Fatal(err)
	}
	instant := func(s string) model.Instant {
		v, err := model.ParseInstant(s + "+08:00")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	type sample struct {
		received, reported, phase string
		instrument                int
	}
	feeds := [][]sample{
		{{"2026-12-30T11:29:59", "2026-12-30T11:29:59", "continuous@09:30", 0}},
		{{"2026-12-30T11:30:01", "2026-12-30T11:29:59", "midday_break", 2},
			{"2026-12-30T13:00:01", "2026-12-30T13:00:01", "continuous@13:00", 1}},
		{{"2026-12-31T09:29:59", "2026-12-30T13:00:01", "between_sessions@09:25", 0},
			{"2026-12-31T09:30:01", "2026-12-31T09:30:01", "continuous@09:30", 1}},
	}
	opened, closed := 0, 0
	p, err := sub.NewProvider(routes, func(_ context.Context, r sub.Request) (sub.Connection[realtime.Message], error) {
		if opened != closed || !slices.Equal(r.IDs, q.IDs) {
			t.Fatal("上次会话尚未释放或重订范围错误")
		}
		feed := feeds[opened]
		opened++
		time.Sleep(time.Until(instant(feed[0].received).Time()))
		i := 0
		return sub.Connection[realtime.Message]{
			Confirmed: r.IDs,
			Close:     func() error { closed++; return nil },
			Read: func() (sub.Event[realtime.Message], error) {
				if i == len(feed) {
					return sub.Event[realtime.Message]{}, model.ErrTransport
				}
				s := feed[i]
				i++
				id := r.IDs[s.instrument]
				at, col := instant(s.reported), instant(s.received)
				time.Sleep(time.Until(col.Time()))
				phase := sub.Update
				if i == 1 {
					phase = sub.Snapshot
				}
				return sub.Event[realtime.Message]{
					Topic: r.Topic, ID: id, OriginalCode: id.Code, Zone: "Asia/Shanghai",
					Phase: phase, At: &at, TradingDay: model.Date(s.reported[:10]),
					Meta: model.Provenance{Source: r.Source, Method: model.MethodCustom, Origin: model.OriginRaw,
						Collected: &col, Precision: model.PrecisionSecond, Coverage: model.Coverage{Market: id.Market}},
				}, nil
			},
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	policy := sub.Recovery{Reconnects: 2, Backoff: time.Second, MaxBackoff: time.Second}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	acks, count := 0, 0
	report, err := p.Consume(ctx, q, policy, func(_ context.Context, d sub.Delivery[realtime.Message]) error {
		if d.Receipt != nil {
			acks++
			if d.Session != acks || !slices.Equal(d.Receipt.Confirmed, q.IDs) {
				t.Fatalf("确认范围 %v", d.Receipt)
			}
			if acks > 1 {
				g := d.Gap
				if g == nil || g.Last.Count != uint64(count) || !g.After.Equal(a.rows[count-1].Last) || !g.Until.Equal(time.Now()) || !slices.Contains(g.Kinds, model.ErrTransport) {
					t.Fatalf("中断窗口不符 %+v", g)
				}
			}
			return nil
		}
		if d.Event == nil || d.Session != acks {
			t.Fatal("未确认会话交付了消息")
		}
		a.record(d.Session, *d.Event)
		count++
		if count == 5 {
			return sub.Stop
		}
		return nil
	})
	if err != nil || report.Sessions != 3 || report.Last.Count != 5 || closed != 3 || len(a.rows) != 5 {
		t.Fatalf("报告 %+v，关闭 %d 次，分段 %d，错误 %v", report, closed, len(a.rows), err)
	}
	for i, want := range slices.Concat(feeds...) {
		row := a.rows[i]
		if row.Phase != want.phase || row.Day != want.received[:10] || (row.DifferentTradingDay == 1) != (want.reported[:10] != row.Day) {
			t.Errorf("第 %d 条记录时段或交易日有误 %+v", i+1, row)
		}
	}
}
