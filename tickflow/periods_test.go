package tickflow_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func scheduledBars(t *testing.T, body string) (*guanchao.Client, *providertest.Recorder) {
	t.Helper()
	r := providertest.NewRecorder(time.Time{}, reply(body))
	c, err := tickflow.NewClient(tickflow.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{sz, sh}},
		guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, r
}

func TestScheduledHistoricalPeriods(t *testing.T) {
	// 2025 年春节前的最后一个交易日同时是该周唯一应报日和一月最后应报日。
	cal, err := cn.Plan(sh.Venue)
	if err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("Shanghai", 8*3600)
	stamp := time.Date(2025, 1, 27, 0, 0, 0, 0, zone)
	for _, w := range []struct {
		p        stock.Period
		from, to model.Date
	}{
		{stock.Week, "2025-01-27", "2025-02-02"},
		{stock.Month, "2025-01-01", "2025-01-31"},
	} {
		t.Run(string(w.p), func(t *testing.T) {
			c, r := scheduledBars(t, barBody(stamp.UnixMilli()))
			q := stock.BarRequest{ID: sh, Period: w.p, Calendar: cal, Dates: model.DateRange{Start: w.from, End: w.to},
				AsOf: time.Date(2025, 2, 3, 8, 0, 0, 0, zone)}
			// 未确认用途和跨日历边界的请求均不得发出。
			unauthorized := selected
			unauthorized.Use = ""
			if _, e := stock.QueryBars(t.Context(), c, unauthorized, q); e == nil {
				t.Fatal("缺少研究用途确认")
			}
			early := q
			early.AsOf = stamp.Add(12 * time.Hour)
			early.Dates.End = "2025-01-27"
			if _, e := stock.QueryBars(t.Context(), c, selected, early); !errors.Is(e, stock.ErrBarBoundary) {
				t.Fatalf("截止日原生查询 %v", e)
			}
			if _, e := stock.Aggregate(t.Context(), c, selected, early, stock.Day); !errors.Is(e, stock.ErrBarBoundary) {
				t.Fatalf("提前使用截止日日线 %v", e)
			}
			got, e := stock.QueryBars(t.Context(), c, selected, q)
			if e != nil || len(got.Result.Records) != 1 || len(r.Calls()) != 1 {
				t.Fatalf("原生历史窗口 %v", e)
			}
			b := got.Result.Records[0].Value
			if b.InProgress || b.Incomplete || b.Status != stock.Provisional || b.Period != w.p || b.Date != "2025-01-27" ||
				b.Window.Dates != q.Dates || got.Result.Meta.Origin != model.OriginRaw || got.From != w.p {
				t.Fatal("闭合窗口与来源定稿混淆")
			}
		})
	}
}

func TestRunningAndClippedPeriods(t *testing.T) {
	cal, err := cn.Plan(sz.Venue)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []stock.Period{stock.Week, stock.Month} {
		t.Run(string(p), func(t *testing.T) {
			q := stock.BarRequest{ID: sz, Period: p, Calendar: cal, Dates: model.DateRange{Start: "2024-01-01", End: "2024-01-03"},
				AsOf: time.Date(2024, 1, 4, 0, 0, 0, 0, time.UTC)}
			// 四日开市前，只有二、三日应报。窗口未完，没有历史缺日报错。
			c, _ := scheduledBars(t, rows)
			out, e := stock.Aggregate(t.Context(), c, selected, q, stock.Day)
			if e != nil || out.Result.Completeness != model.Complete || out.Result.Meta.Origin != model.OriginDerived ||
				out.From != stock.Day || len(out.Result.Records) != 1 {
				t.Fatalf("盘前合成 %v", e)
			}
			b := out.Result.Records[0].Value
			if !b.InProgress || b.Incomplete || b.Status != stock.Provisional || b.Date != q.Dates.End || b.Count != 2 || len(b.Inputs) != 2 {
				t.Fatal("截止前输入完整，周期仍未结束")
			}
			// 同样两根日线，在四日开市后已不足以覆盖截至当时的整个窗口。
			q.AsOf = q.AsOf.Add(2 * time.Hour)
			c, _ = scheduledBars(t, rows)
			out, e = stock.Aggregate(t.Context(), c, selected, q, stock.Day)
			if !errors.Is(e, stock.ErrBarBoundary) || !errors.Is(e, model.ErrPartial) || len(out.Result.Records) != 1 ||
				!out.Result.Records[0].Value.Incomplete || !out.Result.Records[0].Value.InProgress {
				t.Fatalf("未完周期也可能截断 %v", e)
			}
		})
	}
}

func TestNativeLimitRetainsAlignedRow(t *testing.T) {
	// 两行同为一月五日。第二行金额缺失，行数仍已触及一周请求上限。
	body := strings.NewReplacer("1704124800000", "1704384000000", "1704211200000", "1704384000000", "3.12e3", "null").Replace(rows)
	c, _ := scheduledBars(t, body)
	q := period(t, sz, stock.Week, "2024-01-07")
	out, err := stock.QueryBars(t.Context(), c, selected, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, stock.ErrSourceLimit) ||
		!errors.Is(err, model.ErrData) || len(out.Result.Records) != 1 || len(out.Result.Failures) != 2 {
		t.Fatalf("触顶或坏行掩盖有效原生值 %v", err)
	}
	b := out.Result.Records[0].Value
	if b.Date != "2024-01-05" || !b.Incomplete || b.InProgress || b.Status != stock.Provisional {
		t.Fatal("截断历史误作完整窗口")
	}
}

func TestNativeClosedWeekNeedsInstrumentEvidence(t *testing.T) {
	cal, err := cn.Plan(sz.Venue)
	if err != nil {
		t.Fatal(err)
	}
	q := stock.BarRequest{ID: sz, Period: stock.Week, Calendar: cal,
		Dates: model.DateRange{Start: "2024-02-12", End: "2024-02-18"}, AsOf: time.Date(2024, 2, 19, 0, 0, 0, 0, time.UTC)}
	c, _ := scheduledBars(t, `{"data":{}}`)
	out, e := stock.QueryBars(t.Context(), c, selected, q)
	if !errors.Is(e, model.ErrNotCovered) || out.Result.Completeness != model.NotCovered || out.Result.Empty() {
		t.Fatalf("休市不能代替来源覆盖证明 %v", e)
	}
	c, _ = scheduledBars(t, `{"data":{"000008.SZ":{"timestamp":[],"open":[],"high":[],"low":[],"close":[],"volume":[],"amount":[]}}}`)
	out, e = stock.QueryBars(t.Context(), c, selected, q)
	if e != nil || !out.Result.Empty() || len(out.Gaps) != 0 {
		t.Fatalf("休市整周不得补行 %v", e)
	}
}
