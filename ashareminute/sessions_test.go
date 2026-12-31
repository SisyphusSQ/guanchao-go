package ashareminute

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestMinutePlanSessionSelection(t *testing.T) {
	// 上午缺 11:28、11:29、11:30。没有正式临停依据，不能当作已停牌或补成零。
	request, body := input(t, slices.Delete(synthetic(), 118, 121))
	cal, err := cn.Plan(request.ID.Venue)
	if err != nil {
		t.Fatal(err)
	}
	request.Calendar = cal
	request.Dates.End = "2024-01-06"
	request.Halted = map[model.Date]string{"2024-01-03": "样例全天停牌"}
	calls := 0
	c := NewClient(admission.Builtin())
	c.transport = mock(func(*http.Request) (*http.Response, error) { calls++; return response(200, body), nil })
	s, err := c.Open(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	first := request.Dates.Start
	if len(s.At0930) != 1 || s.At0930[0].Input.Volume.Number.String() != "1000" {
		t.Fatal("09:30 必须单列")
	}
	for _, tc := range []struct {
		part       Session
		period     stock.Period
		records    int
		start, end string
	}{
		{Morning, stock.Minute1, 117, "09:30", "11:27"},
		{Morning, stock.Minute60, 2, "09:30", "11:30"},
		{Afternoon, stock.Minute1, 120, "13:00", "15:00"},
		{Afternoon, stock.Minute5, 24, "13:00", "15:00"},
		{Afternoon, stock.Minute15, 8, "13:00", "15:00"},
		{Afternoon, stock.Minute30, 4, "13:00", "15:00"},
		{Afternoon, stock.Minute60, 2, "13:00", "15:00"},
	} {
		t.Run(string(tc.part)+string(tc.period), func(t *testing.T) {
			got, e := s.QuerySession(t.Context(), first, tc.part, tc.period)
			if tc.part == Morning {
				if !errors.Is(e, stock.ErrBarGap) || !errors.Is(e, model.ErrPartial) || len(got.Gaps) != 3 {
					t.Fatalf("上午缺报 %v", e)
				}
			} else if e != nil || len(got.Gaps) != 0 {
				t.Fatalf("上午缺报影响下午 %v", e)
			}
			vals := got.Result.Records
			if len(vals) != tc.records || got.From != stock.Minute1 || (tc.period == stock.Minute1) != (got.Result.Meta.Origin == model.OriginRaw) {
				t.Fatalf("场次、来源或窗口数不符 %d", len(vals))
			}
			a, z := vals[0].Value, vals[len(vals)-1].Value
			if a.Window.Times.Start.Format("15:04") != tc.start || z.Window.Times.End.Format("15:04") != tc.end ||
				!z.At.Time().Equal(z.Window.Times.End) || a.InProgress || z.InProgress || z.Status != stock.Provisional {
				t.Fatal("首尾窗口错误")
			}
			if tc.period == stock.Minute60 {
				if tc.part == Morning && (a.Volume.Normalized.Number.String() != "60" || a.Incomplete || !z.Incomplete || z.Count != 57 || z.Volume.Normalized.Number.String() != "57") {
					t.Fatal("09:30、午休或缺报混入合成")
				}
				if tc.part == Afternoon && (z.Count != 60 || z.Incomplete || z.Volume.Normalized.Number.String() != "180") {
					t.Fatal("收盘阶段被重复计算或遗漏")
				}
			}
		})
	}
	for _, date := range []model.Date{"2024-01-03", "2024-01-06"} {
		if _, e := s.QuerySession(t.Context(), date, Morning, stock.Minute1); !errors.Is(e, calendar.ErrOutsideSession) {
			t.Fatalf("%s 不应有分桶 %v", date, e)
		}
	}
	// 四日全天无输入，也没有个股停牌证据。所选半日保留 120 个应报缺口。
	out, err := s.QuerySession(t.Context(), "2024-01-04", Afternoon, stock.Minute5)
	if !errors.Is(err, stock.ErrBarGap) || len(out.Gaps) != 120 || len(out.Result.Records) != 0 {
		t.Fatalf("误推停牌 %v", err)
	}
	if _, err := s.QuerySession(t.Context(), first, Afternoon, stock.Week); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("误作全日来源")
	}
	day, err := cal.Lookup(first, time.Now())
	if err != nil || len(day.Sessions) != 4 || calls != 1 {
		t.Fatal("原日历被修改或重取文件")
	}
}

func TestMinutePlanRejectsAdjustedSessions(t *testing.T) {
	r, _ := input(t, synthetic())
	cal, err := cn.Plan(r.ID.Venue)
	if err != nil {
		t.Fatal(err)
	}
	d, err := cal.Lookup("2026-07-06", time.Now())
	if err != nil || len(d.Sessions) != 5 {
		t.Fatalf("找不到含盘后的已发布计划 %v", err)
	}
	parts := buckets(d)
	if len(parts) != 2 || parts[1].Period.End.Format("15:04") != "15:00" {
		t.Fatal("盘后不属于文件分钟")
	}
	// 临时缩短早场不能按常规时间下载，未知场次也不能回填。
	r.Dates = model.DateRange{Start: d.Date, End: d.Date}
	d.Sessions[1].Period.End = d.Sessions[1].Period.End.Add(-time.Minute)
	r.Calendar, err = calendar.New(cal.Info(), []calendar.Day{d})
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(admission.Builtin())
	c.transport = mock(func(*http.Request) (*http.Response, error) { t.Fatal("未知场次不应联网"); return nil, nil })
	if _, err := c.Open(t.Context(), r); !errors.Is(err, calendar.ErrSessions) {
		t.Fatalf("误收临时场次 %v", err)
	}
}
