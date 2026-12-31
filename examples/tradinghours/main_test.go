package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/subscription"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

func TestNoCredentials(t *testing.T) {
	q := request(true, true, true)
	var out bytes.Buffer
	err := observe(t.Context(), q, subscription.Recovery{Reconnects: 2, Backoff: time.Second, MaxBackoff: time.Second}, "", &out)
	if !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var v struct {
		Stage  string
		Report subscription.Report
	}
	if len(lines) != 2 || json.Unmarshal([]byte(lines[1]), &v) != nil || v.Stage != "end" || v.Report.Sessions != 0 || v.Report.Attempts != 1 || len(v.Report.Receipt.Missing) != 3 {
		t.Fatal(out.String())
	}
}

func TestTradingHours(t *testing.T) {
	q := request(true, false, true)
	a, err := newAudit(q.IDs)
	if err != nil {
		t.Fatal(err)
	}
	moment := func(raw string) model.Instant {
		x, err := model.ParseInstant(raw + "+08:00")
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, v := range []struct {
		id        int
		at, phase string
	}{
		{0, "2026-12-30T09:15:00", "opening_auction@09:15"},
		{1, "2026-12-30T09:25:00", "between_sessions@09:25"},
		{0, "2026-12-30T15:00:00", "between_sessions@15:00"},
		{0, "2026-12-30T11:29:59", "continuous@09:30"},
		{2, "2026-12-30T11:30:00", "midday_break"},
		{1, "2026-12-30T13:00:00", "continuous@13:00"},
		{0, "2026-12-30T14:57:00", "closing_auction@14:57"},
		{0, "2026-12-30T15:05:00", "after_hours@15:05"},
		{2, "2026-12-30T15:05:00", "after_close"},
		{1, "2026-12-30T15:30:00", "after_close"},
		{1, "2026-12-31T00:01:00", "before_open"},
		{1, "2028-01-03T09:30:00", "unknown"},
	} {
		got := a.phase(q.IDs[v.id], v.at[:10], moment(v.at).Time())
		if got != v.phase {
			t.Errorf("%+v got %s", v, got)
		}
	}
	reported := moment("2026-12-30T13:00:00")
	for i, raw := range []string{"13:00:00.001", "13:00:00.200", "13:00:05", "13:00:11"} {
		collected := moment("2026-12-30T" + raw)
		v := subscription.Event[realtime.Message]{ID: q.IDs[0], Phase: subscription.Update, At: &reported, Meta: model.Provenance{Collected: &collected}, TradingDay: "2026-12-30"}
		if i == 0 {
			v.Phase = subscription.Snapshot
		}
		a.record(1, v)
	}
	collected := moment("2026-12-31T09:30:00")
	a.record(2, subscription.Event[realtime.Message]{ID: q.IDs[0], Phase: subscription.Snapshot, At: &reported, Meta: model.Provenance{Collected: &collected}, TradingDay: "2026-12-30"})
	if len(a.rows) != 2 {
		t.Fatal(a.rows)
	}
	first, last := a.rows[0], a.rows[1]
	if first.Within100MS != 1 || first.Within1S != 1 || first.Within5S != 1 || first.Over5S != 1 || first.Messages != 4 || first.MaxSilenceMS != 6000 || first.Snapshots != 1 || last.DifferentTradingDay != 1 || last.Session != 2 {
		t.Fatal(first, last)
	}
	payload, err := json.Marshal(a.rows)
	if err != nil || !strings.Contains(string(payload), "CN:XSHG:stock:600000") {
		t.Fatal(string(payload), err)
	}
}

func TestInterruptedAtDeadline(t *testing.T) {
	deadline := context.DeadlineExceeded
	r := subscription.Report{Attempts: 2, Sessions: 1, Last: subscription.Position{Session: 1, Count: 1}, Gap: &subscription.Interruption{After: time.Now()}}
	if completed(deadline, deadline, r) {
		t.Error("重连未完成却作为正常结束")
	}
	r.Sessions = 2
	r.Gap.Until = time.Now()
	if completed(deadline, deadline, r) {
		t.Error("最后会话没有收到事件")
	}
	r.Last.Session = 2
	if !completed(deadline, deadline, r) {
		t.Error("正常到期误报失败")
	}
	for _, err := range []error{model.ErrTimeout, model.ErrTransport, model.ErrUnauthorized} {
		if completed(deadline, errors.Join(err, deadline), r) {
			t.Errorf("到期掩盖额外故障 %v", err)
		}
	}
	r.Receipt.Missing = request(true, false, false).IDs
	if completed(deadline, deadline, r) {
		t.Error("回执不完整却作为正常结束")
	}
}
