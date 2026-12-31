package stock_test

import (
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestReportedQuoteVisibility(t *testing.T) {
	v := report(t, stockID("XSHG", "sh"), "00:01", "00:02")
	received := v.Received.Time().UTC() // UTC 上一日，上海同日。
	if age, err := v.AgeAt(received.Add(-time.Second)); err != nil || age != 59*time.Second {
		t.Fatal("纯时差应保留", age, err)
	}
	if v.FreshnessAt(received, time.Minute) != stock.InWindow || v.FreshnessAt(received.Add(1), time.Minute) != stock.Stale {
		t.Fatal("接收时刻和年龄上限均包含边界")
	}
	if f := v.FreshnessAt(received.Add(-1), time.Minute); f != stock.FreshnessUnknown {
		t.Error("尚未接收", f)
	}
	missing := v
	missing.Received = model.Instant{}
	if f := missing.FreshnessAt(received, time.Minute); f != stock.FreshnessUnknown {
		t.Error("接收时刻不明", f)
	}
	for _, stamp := range []model.Instant{moment(t, "2000-01-30", "23:59"), moment(t, sampleDay, "00:03")} {
		v.At = &stamp
		if f := v.FreshnessAt(received.Add(time.Minute), time.Hour); f != stock.FreshnessUnknown {
			t.Error("错日或行情晚于接收", stamp, f)
		}
	}
	v.At = nil
	if v.FreshnessAt(received, time.Hour) != stock.FreshnessUnknown || v.FreshnessAt(received.Add(24*time.Hour), time.Hour) != stock.Stale {
		t.Fatal("只有日期的当日与前日报价应区分")
	}
	v.ServiceStale = true
	if v.FreshnessAt(received.Add(-1), time.Hour) != stock.FreshnessUnknown || v.FreshnessAt(received, time.Hour) != stock.Stale {
		t.Fatal("接收后才能看到上游标旧")
	}
}
