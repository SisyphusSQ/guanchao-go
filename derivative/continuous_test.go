package derivative_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/derivative"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func replayFile(t *testing.T, date model.Date, available, body string) derivative.FutureFile {
	t.Helper()
	file := futureFile(model.VenueSHFE, shfeHeader+body)
	at := instant(t, available+"+08:00")
	file.Date, file.Published = date, model.Publication{At: &at}
	return file
}

// 合成品种。14 日晚竞价及跨午夜的交易段归 17 日；6 月、7 月合约在 17、18 日依次结束交易。
// 各行依次是月份、前结算、开高低、收盘、结算、成交、金额、持仓、持仓增减。
func replayFixture(t *testing.T) (derivative.Data, []derivative.FutureFile, derivative.ContinuousQuery) {
	t.Helper()
	a := fixture(model.VenueSHFE, "T2406", "2024-06")
	b := fixture(model.VenueSHFE, "T2407", "2024-07")
	c := fixture(model.VenueSHFE, "T2409", "2024-09")
	a.LastTrading, a.Expiry = "2024-06-17", "2024-06-21"
	b.LastTrading = "2024-06-18"
	var days []derivative.SessionDay
	for _, date := range []model.Date{"2024-06-13", "2024-06-14", "2024-06-17", "2024-06-18", "2024-06-19"} {
		session := calendar.Session{Kind: calendar.Continuous, Period: span(t, string(date)+"T09:00:00", string(date)+"T15:00:00")}
		d := day(date, calendar.Open, session)
		if date == "2024-06-17" {
			d.Sessions = append(d.Sessions,
				calendar.Session{Kind: derivative.Night, Period: span(t, "2024-06-14T21:00:00", "2024-06-15T02:30:00")},
				calendar.Session{Kind: calendar.OpeningAuction, Period: span(t, "2024-06-14T20:55:00", "2024-06-14T21:00:00")})
		}
		days = append(days, d)
	}
	days = append(days, day("2024-06-15", calendar.Weekend), day("2024-06-16", calendar.Weekend))
	data := derivative.Data{Contracts: []derivative.Contract{c, b, a}, Rules: []derivative.Rule{terms(a), terms(b), terms(c)},
		Schedules: []derivative.Schedule{schedule(a, days...)}}
	files := []derivative.FutureFile{
		replayFile(t, "2024-06-13", "2024-06-13T16:00:00", "2409,,,,,119,120,20,,10,\n2407,,,,,111,112,5,,100,\n2406,,,,,99,98,10,,100,"),
		replayFile(t, "2024-06-14", "2024-06-14T16:00:00", "2409,,,,,120,119,16,,20,\n2406,,,,,100,103,12,,100,\n2407,,,,,110,108,15,,200,"),
		replayFile(t, "2024-06-17", "2024-06-17T16:00:00", "2406,,,,,90,94,90,,900,\n2407,,,,,116,111,30,,400,\n2409,,,,,114,118,25,,50,"),
		replayFile(t, "2024-06-18", "2024-06-18T16:00:00", "2407,,,,,118,120,10,,900,\n2409,,,,,117,119,40,,50,"),
		replayFile(t, "2024-06-19", "2024-06-19T16:00:00", "2409,,,,,121,118,10,,99,"),
	}
	q := derivative.ContinuousQuery{Venue: model.VenueSHFE, Product: "T", Dates: model.DateRange{Start: "2024-06-14", End: "2024-06-19"},
		AsOf: instant(t, "2024-06-20T01:00:00+08:00").Time(), Metric: derivative.MainByInterest}
	return data, files, q
}

func TestContinuousReplay(t *testing.T) {
	data, files, q := replayFixture(t)
	b := book(t, data, files...)
	ctx := context.Background()
	client := guanchao.NewClient()
	if err := b.RegisterContinuous(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: futuresSource.Source, Method: model.MethodCompute}
	got, err := guanchao.Query(ctx, client, derivative.FutureContinuousEndpoint(), sel, q)
	if err != nil || len(got.Records) != 4 || got.Meta.Origin != model.OriginDerived || got.Meta.Method != model.MethodCompute {
		t.Fatal(got, err)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ code, close, settlement, offset, adjusted string }{
		{"T2406", "100", "103", "0", "100"},
		{"T2407", "116", "111", "-10", "106"},
		{"T2407", "118", "120", "-10", "108"},
		{"T2409", "121", "118", "-9", "112"},
	} {
		d := got.Records[i].Value
		if d.Spec.ID.Code != want.code || d.Daily.Spec.Key != d.Spec.Key || d.Daily.Close.String() != want.close ||
			d.Daily.Settlement.String() != want.settlement || d.Offset.String() != want.offset || d.AdjustedClose.String() != want.adjusted {
			t.Fatal(i, d)
		}
	}
	friday, monday := got.Records[0].Value, got.Records[1].Value
	if friday.Candidates[0].Lots.String() != "100" || friday.Candidates[1].Lots.String() != "100" || friday.Roll != nil ||
		monday.Signal.Date != "2024-06-14" || !monday.Start.Equal(instant(t, "2024-06-14T20:55:00+08:00").Time()) ||
		monday.Roll.Reason != derivative.RollMetric || monday.Roll.OldClose.String() != "100" || monday.Roll.NewClose.String() != "110" || monday.Roll.Gap.String() != "10" {
		t.Fatal(friday, monday)
	}
	tuesday, wednesday := got.Records[2].Value, got.Records[3].Value
	if len(tuesday.Candidates) != 2 || tuesday.Roll != nil || len(wednesday.Candidates) != 1 ||
		wednesday.Roll.Reason != derivative.RollExpiry || wednesday.Roll.Gap.String() != "-1" ||
		wednesday.Roll.Anchor != tuesday.Date || wednesday.Roll.Effective != wednesday.Date {
		t.Fatal("过最后交易日后不能用昨日的大持仓续选", tuesday, wednesday)
	}
	q.Metric = derivative.MainByVolume
	byVolume, err := b.Continuous(ctx, q)
	if err != nil || byVolume.Records[0].Value.Spec.ID.Code != "T2409" || byVolume.Records[1].Value.Spec.ID.Code != "T2409" {
		t.Fatal(byVolume, err)
	}
}

func TestContinuousNoLookAhead(t *testing.T) {
	ctx := context.Background()
	for _, metric := range []derivative.MainMetric{derivative.MainByInterest, derivative.MainByVolume} {
		data, files, q := replayFixture(t)
		q.Metric, q.Dates.End = metric, "2024-06-17"
		q.AsOf = instant(t, "2024-06-15T00:01:00+08:00").Time()
		before, err := book(t, data, files[:2]...).Continuous(ctx, q)
		if !errors.Is(err, derivative.ErrCloseMissing) || len(before.Records) != 2 || before.Records[1].Value.Daily != nil {
			t.Fatal("夜盘已有映射，不能有当日收盘", before, err)
		}
		data, files, q = replayFixture(t)
		q.Metric = metric
		// 开始竞价时才公开的大额修订、后来的日表及日历修订均不得改变已生效选择。
		revision := replayFile(t, "2024-06-14", "2024-06-14T20:55:00", "2406,,,,,98,100,9999,,9999,\n2407,,,,,114,112,1,,1,\n2409,,,,,124,122,2,,2,")
		revision.Version = "late"
		s := &data.Schedules[0]
		update := s.Days[2]
		at := instant(t, "2024-06-17T08:00:00+08:00")
		update.Version, update.Revised, update.Sessions = "later", &model.Publication{At: &at}, update.Sessions[:1]
		s.Days = append(s.Days, update)
		after, err := book(t, data, append([]derivative.FutureFile{revision}, files...)...).Continuous(ctx, q)
		if err != nil || len(after.Records) != 4 {
			t.Fatal(after, err)
		}
		for i, early := range before.Records {
			later := after.Records[i].Value
			if !reflect.DeepEqual(later.MainSelection, early.Value.MainSelection) || !reflect.DeepEqual(later.Roll, early.Value.Roll) {
				t.Fatal("未来资料改变历史", i, early, later)
			}
		}
	}
}

func TestContinuousLimits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		modify func(*derivative.FutureFile)
		want   error
	}{
		{"excerpt", func(f *derivative.FutureFile) { f.Excerpt = true }, derivative.ErrReportExcerpt},
		{"omitted", func(f *derivative.FutureFile) {
			f.Reader = strings.NewReader(shfeHeader + "2406,,,,,100,103,12,,100,\n2407,,,,,110,108,15,,200,")
		}, derivative.ErrCandidatePool},
		{"missing", func(f *derivative.FutureFile) {
			f.Reader = strings.NewReader(shfeHeader + "2406,,,,,100,103,12,,100,\n2407,,,,,110,108,15,,,\n2409,,,,,120,119,16,,20,")
		}, derivative.ErrMainMetric},
		{"basis", func(f *derivative.FutureFile) { f.PositionBasis = "" }, derivative.ErrCountingMissing},
		{"unknown-time", func(f *derivative.FutureFile) { f.Published = model.Publication{Day: f.Date, Zone: "Asia/Shanghai"} }, model.ErrTimeUncertain},
		{"before-close", func(f *derivative.FutureFile) {
			at := instant(t, "2024-06-14T10:00:00+08:00")
			f.Published = model.Publication{At: &at}
		}, model.ErrInvalidTime},
		{"late", func(f *derivative.FutureFile) {
			at := instant(t, "2024-06-14T20:55:00+08:00")
			f.Published = model.Publication{At: &at}
		}, model.ErrNotCovered},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, files, q := replayFixture(t)
			tc.modify(&files[1])
			q.Dates.Start = "2024-06-17"
			got, err := book(t, data, files...).Continuous(context.Background(), q)
			if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(got.Records) != 2 || got.Records[0].Value.Date != "2024-06-18" ||
				got.Records[0].Value.Offset != nil || got.Records[1].Value.AdjustedClose != nil || got.Failures[0].Coverage.Dates.Start != "2024-06-17" {
				t.Fatal("失败日不能选主力或跨缺口重置基准", got, err)
			}
		})
	}
}

func TestContinuousMissingRollSides(t *testing.T) {
	for _, body := range []string{
		"2406,,,,,,103,12,,100,\n2407,,,,,110,108,15,,200,",
		"2406,,,,,100,103,12,,100,\n2407,,,,,,108,15,,200,",
	} {
		data, files, q := replayFixture(t)
		files[1].Reader = strings.NewReader(shfeHeader + body + "\n2409,,,,,120,119,16,,20,")
		got, err := book(t, data, files...).Continuous(context.Background(), q)
		if !errors.Is(err, derivative.ErrRollPrice) || len(got.Records) != 4 {
			t.Fatal(got, err)
		}
		for _, row := range got.Records[1:] {
			v := row.Value
			if v.Offset != nil || v.AdjustedClose != nil || v.Daily.Close == nil {
				t.Fatal("保留原价，不拿结算补缺", v)
			}
		}
		r := got.Records[1].Value.Roll
		if r.Gap != nil || (r.OldClose == nil) == (r.NewClose == nil) {
			t.Fatal(r)
		}
	}
}

func TestContinuousNightCancelledAndDayOnly(t *testing.T) {
	data, files, q := replayFixture(t)
	q.Dates = model.DateRange{Start: "2024-06-17", End: "2024-06-17"}
	// 竞价前即已公告取消夜盘，14 日只能确定发布日期的资料到 17 日早盘已可确认。
	s := &data.Schedules[0]
	change := s.Days[2]
	at := instant(t, "2024-06-14T16:30:00+08:00")
	change.Revised, change.Version = &model.Publication{At: &at}, "night-cancelled"
	change.Suspensions = []derivative.Suspension{{Period: span(t, "2024-06-14T20:55:00", "2024-06-15T02:30:00"), Reason: "synthetic cancellation"}}
	change.Sessions = change.Sessions[:1]
	s.Days = append(s.Days, change)
	files[1].Published = model.Publication{Day: files[1].Date, Zone: "Asia/Shanghai"}
	got, err := book(t, data, files...).Continuous(context.Background(), q)
	if err != nil || len(got.Records) != 1 {
		t.Fatal(got, err)
	}
	v := got.Records[0].Value
	if v.CalendarVersion != change.Version || !v.Start.Equal(change.Sessions[0].Period.Start) || v.Spec.ID.Code != "T2407" {
		t.Fatal(v)
	}
}

func TestContinuousGapAndCancellation(t *testing.T) {
	data, files, q := replayFixture(t)
	s := &data.Schedules[0]
	s.Days = s.Days[:len(s.Days)-1]
	b := book(t, data, files...)
	got, err := b.Continuous(context.Background(), q)
	if !errors.Is(err, calendar.ErrGap) || len(got.Records) != 3 || got.Records[1].Value.Date != "2024-06-18" || got.Records[1].Value.Roll != nil {
		t.Fatal("不得假定缺日为周末或跨缺口衔接", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.Continuous(ctx, q); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	q.Venue = "XSIM"
	if _, err := b.Continuous(context.Background(), q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

// 周五夜盘已选定周一的合约。周一日间公布的新场次只参与收盘确认。
func TestContinuousPriceRevision(t *testing.T) {
	for _, tc := range []struct {
		name, end, published, cutoff string
		status                       calendar.Status
		want                         error
	}{
		{"延后收市仍在交易", "17:00", "16:00", "16:20", calendar.Open, derivative.ErrCloseMissing},
		{"收市后仍拒绝早发日表", "17:00", "16:00", "18:00", calendar.Open, model.ErrInvalidTime},
		{"提前收市时发布", "14:00", "14:00", "14:20", calendar.Open, nil},
		{"场次待定", "", "16:00", "16:20", calendar.Open, calendar.ErrSessions},
		{"改为临时休市", "", "16:00", "16:20", calendar.TemporaryClosure, calendar.ErrOutsideSession},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, files, q := replayFixture(t)
			s := &data.Schedules[0]
			change := s.Days[2]
			at := instant(t, "2024-06-17T10:30:00+08:00")
			change.Revised, change.Version = &model.Publication{At: &at}, "revised"
			change.Status, change.Reason = tc.status, "合成场次修订"
			if tc.end == "" {
				change.Sessions = nil
			} else {
				change.Sessions = append([]calendar.Session(nil), change.Sessions...)
				change.Sessions[0].Period.End = instant(t, "2024-06-17T"+tc.end+":00+08:00").Time()
			}
			s.Days = append(s.Days, change)
			published := instant(t, "2024-06-17T"+tc.published+":00+08:00")
			files[2].Published = model.Publication{At: &published}
			q.Dates.End, q.AsOf = "2024-06-17", instant(t, "2024-06-17T"+tc.cutoff+":00+08:00").Time()
			got, err := book(t, data, files...).Continuous(context.Background(), q)
			if !errors.Is(err, tc.want) || len(got.Records) != 2 {
				t.Fatal(got, err)
			}
			d := got.Records[1].Value
			if d.CalendarVersion != "regular" || d.Spec.ID.Code != "T2407" || d.Roll == nil ||
				d.Roll.Gap.String() != "10" || d.Offset.String() != "-10" {
				t.Fatal("收市安排改变了已生效的换月", d)
			}
			if tc.want == nil {
				if d.Daily == nil || d.Daily.Close.String() != "116" || d.AdjustedClose.String() != "106" {
					t.Fatal("提前收市的有效价格应参与调整", d)
				}
			} else if !errors.Is(err, derivative.ErrCloseMissing) || d.Daily != nil || d.AdjustedClose != nil ||
				len(got.Failures) != 1 || got.Failures[0].Coverage.Dates.Start != d.Date {
				t.Fatal("未确认的收盘只应留下当日价格缺口", got, err)
			}
		})
	}
}

func TestContinuousPriceAtNextOpening(t *testing.T) {
	data, files, q := replayFixture(t)
	s := &data.Schedules[0]
	early, late := s.Days[1], s.Days[1]
	noon := instant(t, "2024-06-14T12:00:00+08:00")
	early.Version, early.Revised = "short", &model.Publication{At: &noon}
	early.Sessions = []calendar.Session{{Kind: calendar.Continuous, Period: span(t, "2024-06-14T09:00:00", "2024-06-14T14:00:00")}}
	at := instant(t, "2024-06-14T14:05:00+08:00")
	files[1].Published = model.Publication{At: &at}

	// 周五晚竞价开始时又修订日历和日表。两份新材料均晚于取价、选月和换月的截止时刻。
	opening := instant(t, "2024-06-14T20:55:00+08:00")
	late.Version, late.Revised = "late", &model.Publication{At: &opening}
	s.Days = append(s.Days, early, late)
	revision := replayFile(t, "2024-06-14", "2024-06-14T20:55:00", "2406,,,,,98,100,9999,,9999,\n2407,,,,,114,112,1,,1,\n2409,,,,,124,122,2,,2,")
	revision.Version = "late"
	got, err := book(t, data, append(files, revision)...).Continuous(context.Background(), q)
	if err != nil || len(got.Records) != 4 {
		t.Fatal(got, err)
	}
	friday, monday := got.Records[0].Value, got.Records[1].Value
	if !friday.PriceAsOf.Equal(instant(t, "2024-06-14T20:54:59.999999999+08:00").Time()) ||
		friday.Daily.Close.String() != "100" || monday.Spec.ID.Code != "T2407" || monday.Roll == nil ||
		monday.Roll.OldClose.String() != "100" || monday.Roll.NewClose.String() != "110" || monday.AdjustedClose.String() != "106" {
		t.Fatal(friday, monday)
	}
}
