package szse_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/szse"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 自编通知和独立日数，非真实安排。刻意包含脚本中的小于号、标签与伪正文。
const invented = `<html><head><script>if (a<b) document.write("<script>");</script></head>
<body><h2>关于2025年部分节假日休市安排的通知</h2>
<script>if (x < 3) document.write('一、休市安排')</script>
<p>时间：2024-12-10</p><p>各市场参与人：</p>
<template>一、休市安排</template><noscript>一、休市安排</noscript>
<p>一、休市安排</p><p>（一）春节：2月3日（星期一）至2月4日（星期二）休市，2月5日（星期三）起照常开市。</p>
<p>二、清算交收</p><p>深圳证券交易所</p><p>2024年12月10日</p></body></html>`

func evidence(text string) szse.ConfirmedMonth {
	f := source("2025-02", text)
	f.Published = "2024-12-10"
	f.Format = szse.HolidayHTML
	return szse.ConfirmedMonth{Notice: f, Month: "2025-02", TradingDays: 18, CountVersion: "count-1", Confirmed: "2025-03-05"}
}

func TestConfirmedMonth(t *testing.T) {
	ctx := context.Background()
	only, err := szse.Read(ctx, admission.PersonalCalendar, evidence(invented).Notice)
	if !errors.Is(err, calendar.ErrGap) || len(only.Rows) != 3 {
		t.Fatalf("通知只能证明三天 %v", err)
	}
	r, err := szse.ReadConfirmed(ctx, admission.PersonalCalendar, evidence(invented))
	if err != nil || len(r.Rows) != 28 || len(r.Issues) != 0 || r.Calendar() == nil {
		t.Fatal(err)
	}
	c := r.Calendar()
	before := time.Date(2025, 2, 28, 2, 0, 0, 0, time.UTC)
	same := time.Date(2025, 3, 5, 6, 0, 0, 0, time.UTC)
	after := same.Add(24 * time.Hour)
	if _, err := c.Lookup("2025-02-06", before); !errors.Is(err, calendar.ErrUnpublished) {
		t.Fatal("不得提前使用月度资料", err)
	}
	if _, err := c.Lookup("2025-02-06", same); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("仅有日期的核对日内不可确定", err)
	}
	if d, e := c.Lookup("2025-02-03", before); e != nil || d.Status != calendar.Holiday || d.Published.Day != "2024-12-10" {
		t.Fatal("通知独立生效", d, e)
	}
	if d, e := c.Next("2025-02-01", false, after); e != nil || d.Date != "2025-02-05" {
		t.Fatal("节假日与周末", d, e)
	}
	if d, e := c.Lookup("2025-02-06", after); e != nil || d.Status != calendar.Open || d.Version != "count-1" || d.Published.Day != "2025-03-05" {
		t.Fatal("版本或日期错误", d, e)
	}
	if _, err := c.Next("2025-02-28", false, after); !errors.Is(err, calendar.ErrOutside) {
		t.Fatal("月外不推算", err)
	}
}

func TestUnconfirmedEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(m *szse.ConfirmedMonth)
		want   error
	}{
		{"存在未解释休市", func(m *szse.ConfirmedMonth) { m.TradingDays-- }, szse.ErrIncomplete},
		{"日数超过上界", func(m *szse.ConfirmedMonth) { m.TradingDays++ }, calendar.ErrConflict},
		{"错误统计月", func(m *szse.ConfirmedMonth) { m.Month = "2025-01" }, szse.ErrMonth},
		{"缺日数出处", func(m *szse.ConfirmedMonth) { m.CountVersion = "" }, szse.ErrIncomplete},
		{"提前核对", func(m *szse.ConfirmedMonth) { m.Confirmed = "2025-02-28" }, model.ErrInvalidTime},
		{"脚本未闭合", func(m *szse.ConfirmedMonth) {
			m.Notice.Reader = strings.NewReader(strings.ReplaceAll(invented, "</script>", ""))
		}, szse.ErrFormat},
		{"通知重叠", func(m *szse.ConfirmedMonth) {
			m.Notice.Reader = strings.NewReader(strings.Replace(invented, "二、清算交收", "2月5日（星期三）休市，2月6日（星期四）起照常开市。二、清算交收", 1))
		}, calendar.ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := evidence(invented)
			tc.change(&m)
			r, err := szse.ReadConfirmed(context.Background(), admission.PersonalCalendar, m)
			if !errors.Is(err, tc.want) || r.Calendar() != nil {
				t.Fatalf("不可确认 %v", err)
			}
		})
	}
	m := evidence(invented)
	reader := strings.NewReader(invented)
	m.Notice.Reader = reader
	if _, err := szse.ReadConfirmed(context.Background(), admission.OwnInputs, m); !errors.Is(err, model.ErrUnauthorized) || reader.Len() != len(invented) {
		t.Fatal("用途不匹配时不读文件", err)
	}
}
