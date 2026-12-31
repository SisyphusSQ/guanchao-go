package derivative_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func span(t *testing.T, start, end string) model.TimeRange {
	return model.TimeRange{Start: instant(t, start+"+08:00").Time(), End: instant(t, end+"+08:00").Time()}
}

func day(date model.Date, status calendar.Status, sessions ...calendar.Session) derivative.SessionDay {
	return derivative.SessionDay{Day: calendar.Day{Date: date, Version: "regular", Published: publication, Status: status, Sessions: sessions}}
}

func schedule(c derivative.Contract, days ...derivative.SessionDay) derivative.Schedule {
	return derivative.Schedule{Market: c.ID.Market, Venue: c.ID.Venue, Asset: c.ID.Asset, Product: c.Product, Zone: "Asia/Shanghai", Dates: june, Days: days}
}

// 合成周五夜场归下周一，按场次所属交易日切换规则。周六凌晨及北京时间与 UTC 日期不同。
func TestWeekendSession(t *testing.T) {
	a := fixture(model.VenueSHFE, "T2409", "2024-09")
	other := fixture(model.VenueSHFE, "Q2409", "2024-09")
	other.Product = "Q"
	first, next := terms(a), terms(a)
	first.Valid.End = "2024-06-16"
	next.Valid.Start, next.Version, next.Multiplier = "2024-06-17", "v2", model.DecimalFromInt(20)
	night := calendar.Session{Kind: derivative.Night, Period: span(t, "2024-06-14T21:00:00", "2024-06-15T02:30:00")}
	morning := calendar.Session{Kind: calendar.Continuous, Period: span(t, "2024-06-17T09:00:00", "2024-06-17T11:30:00")}
	weekend := day("2024-06-15", calendar.Weekend)
	s := schedule(a, day("2024-06-17", calendar.Open, morning, night), weekend, day("2024-06-16", calendar.Weekend))
	second := schedule(other, day("2024-06-17", calendar.Open, morning), weekend)
	c := catalog(t, derivative.Data{Contracts: []derivative.Contract{a, other}, Rules: []derivative.Rule{first, next, terms(other)}, Schedules: []derivative.Schedule{s, second}})
	s.Days[0].Sessions[1].Kind = "changed"
	client := guanchao.NewClient()
	if err := c.RegisterSessions(client); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	q := derivative.SessionQuery{Key: a.Key, AsOf: query(t, a).AsOf}
	for stamp, want := range map[string]model.Date{
		"2024-06-14T21:00:00+08:00":           "2024-06-14",
		"2024-06-14T16:00:00.1200Z":           "2024-06-15",
		"2024-06-15T02:29:59.999999999+08:00": "2024-06-15",
	} {
		q.At = instant(t, stamp)
		r, err := guanchao.Query(ctx, client, derivative.SessionEndpoint(), source, q)
		if err != nil || len(r.Records) != 1 {
			t.Fatal("反查夜场", stamp, r, err)
		}
		got := r.Records[0].Value
		date, err := got.Time.LocalDate()
		if err != nil || date != want || got.Time.TradingDay != "2024-06-17" || got.Time.At.String() != stamp || got.Period.Kind != derivative.Night || got.Rule.Multiplier.String() != "20" {
			t.Fatal(stamp, got, err)
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	}
	for stamp, want := range map[string]error{
		"2024-06-15T02:30:00+08:00": calendar.ErrOutsideSession,
		"2024-06-16T21:00:00+08:00": calendar.ErrOutsideSession,
		"2024-06-17T12:30:00+08:00": calendar.ErrOutsideSession,
		"2024-06-18T12:30:00+08:00": calendar.ErrGap,
	} {
		q.At = instant(t, stamp)
		if _, err := c.Session(ctx, q); !errors.Is(err, want) {
			t.Fatal("不应生成场次", stamp, err)
		}
	}
	q.At, q.Key = instant(t, "2024-06-15T01:00:00+08:00"), other.Key
	if _, err := c.Session(ctx, q); !errors.Is(err, calendar.ErrOutsideSession) {
		t.Fatal("另一品种不应借用夜盘", err)
	}
}

func TestSuspensionAndReopening(t *testing.T) {
	a := fixture(model.VenueINE, "T2409", "2024-09")
	night := calendar.Session{Kind: derivative.Night, Period: span(t, "2024-06-14T21:00:00", "2024-06-15T02:30:00")}
	reopened := calendar.Session{Kind: calendar.Continuous, Period: span(t, "2024-06-20T09:00:00", "2024-06-20T11:30:00")}
	original := day("2024-06-20", calendar.Open, night, reopened)
	after := day("2024-06-20", calendar.Open, reopened)
	issued := instant(t, "2024-06-14T18:00:00+08:00")
	after.Version, after.Revised = "notice", &model.Publication{At: &issued}
	after.Suspensions = []derivative.Suspension{{Period: night.Period, Reason: "节前取消夜盘"}}
	s := schedule(a, after, day("2024-06-17", calendar.Holiday), original)
	c := catalog(t, derivative.Data{Contracts: []derivative.Contract{a}, Rules: []derivative.Rule{terms(a)}, Schedules: []derivative.Schedule{s}})
	ctx := context.Background()
	q := derivative.SessionQuery{Key: a.Key, At: instant(t, "2024-06-14T21:30:00+08:00"), AsOf: instant(t, "2024-06-14T17:59:59+08:00").Time()}
	before, err := c.Session(ctx, q)
	if err != nil || before.Time.TradingDay != "2024-06-20" || before.Version != "regular" {
		t.Fatal("提前使用取消通知", before, err)
	}
	q.AsOf = issued.Time()
	client := guanchao.NewClient()
	if err := c.RegisterSessions(client); err != nil {
		t.Fatal(err)
	}
	cancelled, err := guanchao.Query(ctx, client, derivative.SessionEndpoint(), source, q)
	var detail *derivative.ContractError
	if !errors.Is(err, derivative.ErrSuspended) || len(cancelled.Records) != 0 || !errors.As(err, &detail) || detail.Version != "notice" ||
		detail.Reason != "节前取消夜盘" || detail.Date != "2024-06-20" {
		t.Fatal("停夜盘原因丢失", cancelled, err)
	}
	q.At = instant(t, "2024-06-17T10:00:00+08:00")
	if _, err := c.Session(ctx, q); !errors.Is(err, calendar.ErrOutsideSession) {
		t.Fatal("节假日", err)
	}
	q.At = instant(t, "2024-06-20T09:00:00+08:00")
	got, err := c.Session(ctx, q)
	if err != nil || got.Time.TradingDay != "2024-06-20" || got.Version != "notice" || got.Period.Kind != calendar.Continuous {
		t.Fatal("复市日盘丢失", got, err)
	}
}

func TestSessionEvidence(t *testing.T) {
	a := fixture(model.VenueCFFEX, "T2409", "2024-09")
	p := calendar.Session{Kind: calendar.Continuous, Period: span(t, "2024-06-17T09:30:00", "2024-06-17T11:30:00")}
	d := day("2024-06-17", calendar.Open, p)
	q := derivative.SessionQuery{Key: a.Key, At: instant(t, "2024-06-17T09:45:00+08:00"), AsOf: query(t, a).AsOf}
	ctx := context.Background()
	for _, tc := range []struct {
		data derivative.Data
		want error
	}{
		{derivative.Data{Contracts: []derivative.Contract{a}}, calendar.ErrSessions},
		{derivative.Data{Contracts: []derivative.Contract{a}, Schedules: []derivative.Schedule{schedule(a, d)}}, derivative.ErrRuleMissing},
		{derivative.Data{Contracts: []derivative.Contract{a}, Schedules: []derivative.Schedule{schedule(a, d, day("2024-06-18", calendar.Open, p))}}, calendar.ErrConflict},
	} {
		_, err := catalog(t, tc.data).Session(ctx, q)
		if !errors.Is(err, tc.want) {
			t.Fatal(tc.want, err)
		}
	}
	d.Suspensions = []derivative.Suspension{{Period: p.Period, Reason: "临时休市"}}
	if _, err := derivative.NewCatalog(source.Source, derivative.Data{Contracts: []derivative.Contract{a}, Schedules: []derivative.Schedule{schedule(a, d)}}); !errors.Is(err, calendar.ErrConflict) {
		t.Fatal("同一版的停盘与交易重叠", err)
	}
}

// 同品种最后交易日提前收市，不能因为另一月份尚在交易就放行到期月。
func TestSessionGroups(t *testing.T) {
	near := fixture("HKFE", "example-near", "2025-09")
	near.ID.Market, near.Product = "HK", "HSI"
	near.LastTrading, near.Expiry, near.SessionGroup = "2025-09-29", "2025-09-29", "expiry"
	next := near
	next.ID.Code, next.Month, next.LastTrading, next.Expiry, next.SessionGroup = "example-next", "2025-10", "2025-10-30", "2025-10-30", ""
	dates := model.DateRange{Start: "2025-09-29", End: "2025-09-29"}
	data := derivative.Data{Contracts: []derivative.Contract{near, next}}
	for _, c := range data.Contracts {
		r := terms(c)
		r.Valid, r.PriceUnit, r.Currency, r.Tick = dates, "指数点", model.CurrencyHKD, model.DecimalFromInt(1)
		r.Multiplier, r.MultiplierUnit, r.Settlement = model.DecimalFromInt(50), "港元/点", "现金"
		data.Rules = append(data.Rules, r)
		end := "16:30:00"
		if c.SessionGroup != "" {
			end = "16:00:00"
		}
		afternoon := calendar.Session{Kind: calendar.Continuous, Period: span(t, "2025-09-29T13:00:00", "2025-09-29T"+end)}
		d := day("2025-09-29", calendar.Open, afternoon)
		d.Published = model.Publication{Day: "2024-05-17", Zone: "Asia/Hong_Kong"}
		v := schedule(c, d)
		v.Dates, v.Zone, v.SessionGroup = dates, "Asia/Hong_Kong", c.SessionGroup
		data.Schedules = append(data.Schedules, v)
	}
	c := catalog(t, data)
	ctx := context.Background()
	q := derivative.SessionQuery{Key: near.Key, AsOf: instant(t, "2025-09-29T16:15:00+08:00").Time(), At: instant(t, "2025-09-29T08:15:00Z")}
	if _, err := c.Session(ctx, q); !errors.Is(err, calendar.ErrOutsideSession) {
		t.Fatal("到期月错误借用常规收市时间", err)
	}
	q.Key = next.Key
	got, err := c.Session(ctx, q)
	if err != nil || got.Time.Zone != "Asia/Hong_Kong" || got.Rule.Multiplier.String() != "50" {
		t.Fatal(got, err)
	}
	buf, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var back derivative.Session
	if err := json.Unmarshal(buf, &back); err != nil || back.Contract.Published.Day != publication.Day || back.SchedulePublished.Day != "2024-05-17" {
		t.Fatal("序列化混淆了合约与日历的发布时间", back, err)
	}
}

func TestHistoricalOverlap(t *testing.T) {
	a := fixture(model.VenueSHFE, "T2409", "2024-09")
	session := calendar.Session{Kind: derivative.Night, Period: span(t, "2024-06-14T21:00:00", "2024-06-15T02:30:00")}
	first := day("2024-06-17", calendar.Open, session)
	later := day("2024-06-18", calendar.Open, session)
	later.Published = model.Publication{Day: "2024-06-20", Zone: "Asia/Shanghai"}
	c := catalog(t, derivative.Data{Contracts: []derivative.Contract{a}, Rules: []derivative.Rule{terms(a)}, Schedules: []derivative.Schedule{schedule(a, first, later)}})
	q := derivative.SessionQuery{Key: a.Key, AsOf: query(t, a).AsOf, At: instant(t, "2024-06-15T00:00:00+08:00")}
	got, err := c.Session(context.Background(), q)
	if err != nil || got.Time.TradingDay != "2024-06-17" {
		t.Fatal("未来公告改变历史时段", got, err)
	}
	q.AsOf = instant(t, "2024-06-21T10:00:00+08:00").Time()
	if _, err := c.Session(context.Background(), q); !errors.Is(err, calendar.ErrConflict) {
		t.Fatal("两个可见交易日覆盖同一时刻", err)
	}
}
