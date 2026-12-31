package tickflow_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func beijingRequest(t *testing.T, p stock.Period) (tickflow.BeijingSeries, stock.BarRequest) {
	t.Helper()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920000"}
	cal, err := cn.Plan(id.Venue)
	if err != nil {
		t.Fatal(err)
	}
	s := tickflow.BeijingSeries{ID: id, Period: p, Dates: model.DateRange{Start: "2025-11-01", End: "2025-11-30"}, Reference: "security-v1"}
	q := stock.BarRequest{ID: id, Calendar: cal, Period: p, Dates: s.Dates, AsOf: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)}
	switch p {
	case stock.Day:
		q.Dates = model.DateRange{Start: "2025-11-28", End: "2025-11-28"}
	case stock.Week:
		q.Dates.Start = "2025-11-24"
	}
	return s, q
}

func bjStamp(day int) int64 {
	return time.Date(2025, 11, day, 0, 0, 0, 0, time.FixedZone("Shanghai", 8*3600)).UnixMilli()
}

func bjRow(day int) string {
	return strings.Replace(barBody(bjStamp(day)), "600008.SH", "920000.BJ", 1)
}

func bjClient(t *testing.T, body string, series ...tickflow.BeijingSeries) (*guanchao.Client, *providertest.Recorder) {
	t.Helper()
	tr := providertest.NewRecorder(time.Time{}, reply(body))
	c, err := tickflow.NewBeijingClient(tickflow.Config{Transport: tr}, series, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, tr
}

func TestBeijingRawUnits(t *testing.T) {
	for _, period := range []stock.Period{stock.Day, stock.Week, stock.Month} {
		s, q := beijingRequest(t, period)
		other := s
		other.ID.Code = "920001"
		other.VolumeUnit, other.AmountUnit, other.UnitReference = model.UnitShare, model.UnitCurrency, "other"
		c, tr := bjClient(t, bjRow(28), s, other)
		var e error
		if period == stock.Day {
			_, e = stock.QueryDaily(t.Context(), c, selected, stock.DailyRequest{ID: s.ID, Dates: q.Dates})
		} else {
			_, e = stock.QueryBars(t.Context(), c, selected, q)
		}
		if !errors.Is(e, model.ErrUnitMismatch) || len(tr.Calls()) != 0 {
			t.Fatalf("跨券借用单位 %s %v", period, e)
		}
		r, err := guanchao.Query(t.Context(), c, tickflow.BeijingBarsEndpoint(), selected, q)
		if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnitMismatch) || len(r.Records) != 1 || len(tr.Calls()) != 1 {
			t.Fatalf("%s 原报 %v %+v", period, err, r)
		}
		v := r.Records[0].Value
		if v.Date != "2025-11-28" || v.Window != q.Dates || v.Period != period || v.Reference != "security-v1" || v.Volume.Number.String() != "9" || v.Amount.Number.String() != "10200.00" || v.Volume.Unit != "" || v.Amount.Unit != "" || v.Lot != nil || v.Open.Currency != model.CurrencyCNY || v.Basis != stock.Unadjusted || v.Status != stock.Provisional {
			t.Fatalf("错误推断 %+v", v)
		}
		if _, err := v.Volume.Convert(model.UnitShare, nil); !errors.Is(err, model.ErrUnitMismatch) {
			t.Fatal(err)
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBeijingExplicitUnits(t *testing.T) {
	for _, p := range []stock.Period{stock.Day, stock.Week, stock.Month} {
		s, q := beijingRequest(t, p)
		s.VolumeUnit, s.AmountUnit, s.SharesPerLot, s.UnitReference = model.UnitLot, model.UnitThousand, 10, "synthetic"
		c, _ := bjClient(t, bjRow(28), s)
		var d stock.DailyBar
		if p == stock.Day {
			r, e := stock.QueryDaily(t.Context(), c, selected, stock.DailyRequest{ID: s.ID, Dates: q.Dates, Expected: []model.Date{"2025-11-28"}})
			if e != nil || len(r.Result.Records) != 1 {
				t.Fatalf("原生日线 %v %+v", e, r)
			}
			d = r.Result.Records[0].Value
		} else {
			r, e := stock.QueryBars(t.Context(), c, selected, q)
			if e != nil || len(r.Result.Records) != 1 {
				t.Fatalf("原生周期 %v %+v", e, r)
			}
			d = r.Result.Records[0].Value.DailyBar
		}
		if d.Volume.Normalized.Number.String() != "90" || d.Amount.Normalized.Number.Cmp(model.DecimalFromInt(10200000)) != 0 || !strings.HasSuffix(d.Version, ".synthetic") {
			t.Fatalf("未按声明换算 %+v", d)
		}
	}
}

func TestBeijingSeriesBoundaries(t *testing.T) {
	s, q := beijingRequest(t, stock.Week)
	tr := providertest.NewRecorder(time.Time{})
	conf := tickflow.Config{Transport: tr}
	if _, e := tickflow.NewBeijingClient(conf, []tickflow.BeijingSeries{s, s}); e == nil {
		t.Fatal("重叠")
	}
	for _, edit := range []func(*tickflow.BeijingSeries){
		func(v *tickflow.BeijingSeries) { v.ID.Code = "830001" },
		func(v *tickflow.BeijingSeries) { v.Dates.Start = "2025-10-08" },
		func(v *tickflow.BeijingSeries) { v.Reference = "" },
		func(v *tickflow.BeijingSeries) { v.VolumeUnit = model.UnitShare },
		func(v *tickflow.BeijingSeries) {
			v.UnitReference = "not-a-lot"
			v.VolumeUnit = model.UnitLot
			v.AmountUnit = model.UnitCurrency
		},
		func(v *tickflow.BeijingSeries) { v.Period = stock.Minute1 },
	} {
		x := s
		edit(&x)
		if _, e := tickflow.NewBeijingClient(conf, []tickflow.BeijingSeries{x}); e == nil {
			t.Fatalf("声明无效 %+v", x)
		}
	}
	c, tr := bjClient(t, bjRow(27), s)
	for _, edit := range []func(*stock.BarRequest){
		func(v *stock.BarRequest) { v.ID.Code = "920001" },
		func(v *stock.BarRequest) { v.Dates.Start = "2025-10-27" },
		func(v *stock.BarRequest) { v.Dates.End = "2025-11-28" },
		func(v *stock.BarRequest) { v.AsOf = time.UnixMilli(bjStamp(28)) },
		func(v *stock.BarRequest) { v.Period = stock.Day },
	} {
		x := q
		edit(&x)
		if _, e := guanchao.Query(t.Context(), c, tickflow.BeijingBarsEndpoint(), selected, x); e == nil || len(tr.Calls()) != 0 {
			t.Fatalf("错误出站 %v", e)
		}
	}
	q.Halted = map[model.Date]string{"2025-11-28": "suspension"}
	r, e := guanchao.Query(t.Context(), c, tickflow.BeijingBarsEndpoint(), selected, q)
	if !errors.Is(e, model.ErrUnitMismatch) || len(r.Records) != 1 || r.Records[0].Value.Date != "2025-11-27" {
		t.Fatalf("整日停牌 %v %+v", e, r)
	}
}

func TestBeijingReportedFailures(t *testing.T) {
	s, q := beijingRequest(t, stock.Week)
	duplicate := strings.Replace(rows, "000008.SZ", "920000.BJ", 1)
	duplicate = strings.Replace(duplicate, "1704124800000,1704211200000", fmt.Sprintf("%d,%d", bjStamp(28), bjStamp(28)), 1)
	for _, tc := range []struct {
		body   string
		causes []error
	}{
		{bjRow(27), []error{stock.ErrBarGap, stock.ErrBarAlignment}},
		{duplicate, []error{guanchao.ErrTruncated, stock.ErrBarConflict}},
		{strings.Replace(bjRow(28), "[11.5]", "[14]", 1), []error{model.ErrData}},
		{`{"data":{}}`, []error{model.ErrNotCovered}},
	} {
		c, _ := bjClient(t, tc.body, s)
		r, e := guanchao.Query(t.Context(), c, tickflow.BeijingBarsEndpoint(), selected, q)
		for _, cause := range tc.causes {
			if !errors.Is(e, cause) || len(r.Records) != 0 {
				t.Fatalf("需要 %v，得到 %v %+v", cause, e, r)
			}
		}
	}
}

func TestBeijingCalendarCoverage(t *testing.T) {
	s, q := beijingRequest(t, stock.Day)
	const empty = `{"data":{"920000.BJ":{"timestamp":[],"open":[],"high":[],"low":[],"close":[],"volume":[],"amount":[]}}}`
	c, _ := bjClient(t, empty, s)
	q.Dates = model.DateRange{Start: "2025-11-29", End: "2025-11-30"}
	closed, e := guanchao.Query(t.Context(), c, tickflow.BeijingBarsEndpoint(), selected, q)
	if e != nil || !closed.Empty() {
		t.Fatalf("休市 %v %+v", e, closed)
	}
	q.Dates = model.DateRange{Start: "2025-11-27", End: "2025-11-28"}
	for _, bad := range []bool{false, true} {
		body := bjRow(28)
		if bad {
			body = strings.Replace(body, "[9]", "[-1]", 1)
		}
		c, _ = bjClient(t, body, s)
		r, err := guanchao.Query(t.Context(), c, tickflow.BeijingBarsEndpoint(), selected, q)
		if !errors.Is(err, stock.ErrBarGap) || len(r.Failures) != 2 || bad && !errors.Is(err, model.ErrData) || !bad && len(r.Records) != 1 {
			t.Fatalf("缺报与实际收到的字段分别核实 %v %+v", err, r)
		}
		for _, f := range r.Failures {
			if errors.Is(f.Err, stock.ErrBarGap) && f.Coverage.Dates.Start != "2025-11-27" {
				t.Fatalf("误报缺口 %+v", f)
			}
		}
	}
}

func TestBeijingHaltOnClosure(t *testing.T) {
	s, q := beijingRequest(t, stock.Week)
	q.Dates.Start = "2025-11-17"
	q.Halted = map[model.Date]string{"2025-11-22": "claim"}
	body := strings.Replace(rows, "000008.SZ", "920000.BJ", 1)
	body = strings.Replace(body, "1704124800000,1704211200000", fmt.Sprintf("%d,%d", bjStamp(21), bjStamp(28)), 1)
	c, tr := bjClient(t, body, s)
	r, e := guanchao.Query(t.Context(), c, tickflow.BeijingBarsEndpoint(), selected, q)
	if len(tr.Calls()) != 1 || !errors.Is(e, calendar.ErrConflict) || !errors.Is(e, model.ErrUnitMismatch) || errors.Is(e, stock.ErrBarGap) || errors.Is(e, stock.ErrBarAlignment) ||
		len(r.Records) != 1 || r.Records[0].Value.Date != "2025-11-28" {
		t.Fatalf("仅保留无冲突的一周，量额单位仍未证 %v %d", e, len(r.Records))
	}

	s, q = beijingRequest(t, stock.Day)
	s.VolumeUnit, s.AmountUnit, s.UnitReference = model.UnitShare, model.UnitCurrency, "fixture"
	q.Dates.End = "2025-11-29"
	q.Halted = map[model.Date]string{q.Dates.End: "claim"}
	c, tr = bjClient(t, bjRow(28), s)
	r, e = guanchao.Query(t.Context(), c, tickflow.BeijingBarsEndpoint(), selected, q)
	var day *calendar.DayError
	if !errors.Is(e, model.ErrPartial) || !errors.Is(e, calendar.ErrConflict) || !errors.As(e, &day) || day.Date != q.Dates.End ||
		len(r.Records) != 1 || r.Records[0].Value.Date != "2025-11-28" || len(tr.Calls()) != 1 {
		t.Fatalf("应保留前一开市日并指出休市冲突日期 %v %d", e, len(r.Records))
	}
}
