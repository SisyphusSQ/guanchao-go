package stock_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestAlignIntraday(t *testing.T) {
	id := model.InstrumentID{Market: "CN", Asset: "stock", Venue: "XSHG", Code: "600000"}
	cal, err := cn.Plan(id.Venue)
	if err != nil {
		t.Fatal(err)
	}
	stamp := func(clock string) model.Instant {
		at, e := model.ParseInstant("2026-12-30T" + clock + "+08:00")
		if e != nil {
			t.Fatal(e)
		}
		return at
	}
	terms := stock.MinuteTerms{Label: stock.StartLabel, Sessions: []calendar.SessionKind{calendar.Continuous, calendar.ClosingAuction}, Reference: "fixture-labels"}
	read := func(received string, clocks ...string) model.Result[stock.IntradayPoint] {
		at := stamp(received)
		r := model.Result[stock.IntradayPoint]{Completeness: model.Complete, Meta: model.Provenance{Source: "fixture", Origin: model.OriginRaw, Method: model.MethodCustom, Precision: model.PrecisionMinute, Collected: &at, Coverage: model.Coverage{Market: "CN"}}}
		for i, c := range clocks {
			v := stamp(c + ":00")
			p := model.DecimalFromInt(int64(i + 10))
			row := stock.IntradayPoint{ID: id, Symbol: "sh600000", Version: "minute", Date: "2026-12-30", Zone: "Asia/Shanghai", Clock: c[:2] + c[3:], At: &v, Price: &p, Currency: "CNY", Received: at}
			r.Records = append(r.Records, model.Record[stock.IntradayPoint]{Value: row})
		}
		return r
	}
	// 同一标签两次取得，第一帧保留，第二帧独立更新。
	morning := read("09:30:15", "09:30")
	first, err := stock.AlignIntraday(id, cal, morning, terms)
	if err != nil || len(first.Slots) != 1 || first.Slots[0].Row != 0 || !first.Slots[0].InProgress || first.Missing != 0 {
		t.Fatal(first, err)
	}
	previous := &model.DateRange{Start: "2026-12-29", End: "2026-12-29"}
	for _, c := range []model.Coverage{
		{Market: "HK"},
		{Market: "CN", Dates: previous},
		{Market: "CN", Times: &model.TimeRange{Start: stamp("09:31:00").Time(), End: stamp("09:32:00").Time()}},
	} {
		for _, scope := range []string{"row", "batch"} {
			r := read("09:30:15", "09:30")
			m := r.Meta
			r.Records[0].Meta = &m
			if scope == "row" {
				m.Coverage = c
			} else {
				r.Meta.Coverage = c
			}
			if _, err := stock.AlignIntraday(id, cal, r, terms); !errors.Is(err, model.ErrInvalidResult) {
				t.Errorf("覆盖与原报冲突 %s %+v: %v", scope, c, err)
			}
		}
	}
	afternoon := read("13:00:20", "13:00", "09:30", "11:29", "12:00")
	second, err := stock.AlignIntraday(id, cal, afternoon, terms)
	if !errors.Is(err, stock.ErrBarAlignment) || !errors.Is(err, stock.ErrBarGap) || len(second.Unplaced) != 1 || len(second.Slots) != 121 || second.Missing != 118 || second.Slots[120].Row != 0 || !second.Slots[120].InProgress {
		t.Fatal(second.Missing, second.Unplaced, err)
	}
	if first.Slots[0].Period != second.Slots[0].Period || second.Slots[0].Row != 1 || second.Slots[0].InProgress || morning.Records[0].Value.Price.Cmp(*afternoon.Records[1].Value.Price) == 0 {
		t.Fatal("跨批次动态点丢失")
	}
	terms.Label = stock.EndLabel
	terms.Sessions = append(terms.Sessions, calendar.OpeningAuction, calendar.AfterHours)
	last := read("15:31:00", "09:25", "09:30", "09:31", "11:30", "13:01", "14:57", "14:58", "15:00", "15:30")
	report, err := stock.AlignIntraday(id, cal, last, terms)
	if !errors.Is(err, model.ErrPartial) || len(report.Slots) != 275 || len(report.Unplaced) != 1 || report.Unplaced[0] != 1 || report.Slots[9].Session != calendar.OpeningAuction || report.Slots[249].Session != calendar.ClosingAuction || report.Slots[274].Session != calendar.AfterHours {
		t.Fatal("开收竞价与盘后", len(report.Slots), report.Unplaced, err)
	}
	conflict := read("10:00:00", "09:31", "09:31", "09:32", "09:33")
	old, _ := model.ParseInstant("2026-12-29T09:32:00+08:00")
	v := &conflict.Records[2].Value
	v.Date, v.At = "2026-12-29", &old
	v = &conflict.Records[3].Value
	v.Date, v.At = "", nil
	report, err = stock.AlignIntraday(id, cal, conflict, terms)
	if !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrNotCovered) || len(report.Unplaced) != 3 || len(report.Earlier) != 1 || report.Slots[10].Row != -1 {
		t.Fatal(report.Unplaced, report.Earlier, err)
	}
	terms.Reference = ""
	if _, err := stock.AlignIntraday(id, cal, last, terms); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}
