package szse_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/szse"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var asOf = time.Date(2000, 4, 1, 0, 0, 0, 0, time.UTC)

func source(month, data string) szse.File {
	return szse.File{
		Reader: strings.NewReader(data), Format: szse.MonthJSON, Market: model.MarketCN, Venue: model.VenueXSHE,
		Month: month, Published: "1999-12-20", Version: "synthetic-a",
	}
}

// 逐日标记均为人工构造，特意包括周六开市。
func fixture(month string, n int, opens ...int) string {
	flags := make([]int, n)
	for _, i := range opens {
		flags[i-1] = 1
	}
	records := make([]string, n)
	for i, flag := range flags {
		records[i] = fmt.Sprintf(`{"jyrq":"%s-%02d","jybz":"%d","zrxh":%d}`, month, i+1, flag, i+1)
	}
	return `{"data":[` + strings.Join(records, ",") + `]}`
}

func TestEntireMonth(t *testing.T) {
	ctx := context.Background()
	result, err := szse.Read(ctx, admission.PersonalCalendar,
		source("2000-01", fixture("2000-01", 31, 31)),
		source("2000-02", fixture("2000-02", 29, 3, 5, 28)),
		source("2000-03", fixture("2000-03", 31, 2)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 91 || result.Rows[33].Flag != "1" || result.Rows[33].Number != 3 || result.Rows[33].File != 2 ||
		!strings.Contains(result.Rows[33].Raw, "zrxh") {
		t.Fatal("未保留原始行")
	}
	// 修改外部记录不应改变已导入的日历。
	result.Rows[33].Status = calendar.Closed
	c := result.Calendar()
	for i := 1; i <= 29; i++ {
		date := model.Date(fmt.Sprintf("2000-02-%02d", i))
		d, err := c.Lookup(date, asOf)
		if err != nil || d.Version != "synthetic-a" || d.Published.Day != "1999-12-20" || d.Published.Zone != szse.Zone {
			t.Fatalf("来源字段不符 %s %v", date, err)
		}
		expected := calendar.Closed
		if i == 3 || i == 5 || i == 28 {
			expected = calendar.Open
		}
		if d.Status != expected {
			t.Fatalf("状态错误 %s", date)
		}
		prev, wantNext := model.Date("2000-01-31"), model.Date("2000-03-02")
		switch {
		case i > 28:
			prev = "2000-02-28"
		case i > 5:
			prev = "2000-02-05"
		case i > 3:
			prev = "2000-02-03"
		}
		switch {
		case i < 3:
			wantNext = "2000-02-03"
		case i < 5:
			wantNext = "2000-02-05"
		case i < 28:
			wantNext = "2000-02-28"
		}
		p, err := c.Previous(date, false, asOf)
		if err != nil || p.Date != prev {
			t.Fatalf("前交易日错误 %s", date)
		}
		n, err := c.Next(date, false, asOf)
		if err != nil || n.Date != wantNext {
			t.Fatalf("后交易日错误 %s", date)
		}
	}
	for _, tt := range []struct {
		cutoff string
		want   error
	}{
		{"1999-12-19", calendar.ErrUnpublished},
		{"1999-12-20", model.ErrTimeUncertain},
	} {
		at, _ := time.Parse(time.DateOnly, tt.cutoff)
		if _, err := c.Lookup("2000-02-05", at); !errors.Is(err, tt.want) {
			t.Fatal(err)
		}
	}
	if _, err := c.Next("2000-03-31", false, asOf); !errors.Is(err, calendar.ErrOutside) {
		t.Fatal("不能推测下月")
	}
	client := guanchao.NewClient()
	if err := result.Register(client); err != nil {
		t.Fatal(err)
	}
	q := calendar.Request{Market: model.MarketCN, Venue: model.VenueXSHE, Zone: szse.Zone, AsOf: asOf,
		Dates: model.DateRange{Start: "2000-02-01", End: "2000-02-29"}}
	s := guanchao.Selection{Source: szse.Source, Method: model.MethodFile}
	if _, err := guanchao.Query(ctx, client, calendar.Endpoint(), s, q); !errors.Is(err, admission.ErrConditions) {
		t.Fatal("查询漏核用途")
	}
	s.Use = admission.PersonalCalendar
	got, err := guanchao.Query(ctx, client, calendar.Endpoint(), s, q)
	if err != nil || len(got.Records) != 29 || got.Meta.Method != model.MethodFile || got.Meta.Source != "s15" || got.Meta.Origin != model.OriginRaw {
		t.Fatalf("客户端来源与覆盖 %v", err)
	}
}

func TestDamagedMonth(t *testing.T) {
	data := fixture("2000-02", 28, 1, 3)
	data = strings.Replace(data, `"jybz":"0"`, `"jybz":"?"`, 1)
	data = strings.TrimSuffix(data, "]}") + `,{"jyrq":"2000-02-01","jybz":1},{"jyrq":"2000-02-03","jybz":0},{"jyrq":"2000-01-31","jybz":"0"}]}`
	r, err := szse.Read(context.Background(), admission.PersonalCalendar, source("2000-02", data))
	for _, want := range []error{model.ErrPartial, szse.ErrDuplicate, szse.ErrFlag, calendar.ErrConflict, szse.ErrMonth, calendar.ErrGap} {
		if !errors.Is(err, want) {
			t.Fatalf("遗漏异常 %v", want)
		}
	}
	if len(r.Issues) != 5 || r.Rows[1].Flag != "?" {
		t.Fatal("应保留所有问题行")
	}
	for _, issue := range r.Issues {
		if errors.Is(issue, calendar.ErrConflict) && (issue.Number != 30 || issue.First != 3) {
			t.Fatal("缺少冲突双方行号")
		}
		if errors.Is(issue, calendar.ErrGap) && issue.Date != "2000-02-29" {
			t.Fatal("漏日日期错误")
		}
	}
	c := r.Calendar()
	if d, err := c.Lookup("2000-02-01", asOf); err != nil || d.Status != calendar.Open {
		t.Fatal("重复值应保留一次")
	}
	for _, date := range []model.Date{"2000-02-02", "2000-02-03", "2000-02-29"} {
		if _, err := c.Lookup(date, asOf); !errors.Is(err, calendar.ErrGap) {
			t.Fatal("缺口被自动填充")
		}
	}
	if _, err := c.Next("2000-02-01", false, asOf); !errors.Is(err, calendar.ErrGap) {
		t.Fatal("跨过未知日期")
	}
}

func TestCannotInferCoverage(t *testing.T) {
	for _, data := range []string{`{"data":[]}`, `{"data":[{"jyrq":"2000-02-01","jybz":"1"}]}`} {
		r, err := szse.Read(context.Background(), admission.PersonalCalendar, source("2000-02", data))
		if !errors.Is(err, calendar.ErrGap) {
			t.Fatal("缺日没有被报告")
		}
		if _, err := r.Calendar().Lookup("2000-02-03", asOf); !errors.Is(err, calendar.ErrGap) {
			t.Fatal("开市列表不能反推休市")
		}
	}
	for _, data := range []string{`{"data":[],"data":[]}`, `{"data":null}`, `{"data":[`, `{"data":[]}{}`} {
		r, err := szse.Read(context.Background(), admission.PersonalCalendar, source("2000-02", data))
		if !errors.Is(err, szse.ErrFormat) || r.Calendar() != nil {
			t.Fatal("损坏容器不应提供快照")
		}
	}
	data := `{"data":[{"jyrq":"2000-02-01","jybz":1,"jybz":0}]}`
	r, err := szse.Read(context.Background(), admission.PersonalCalendar, source("2000-02", data))
	if !errors.Is(err, szse.ErrFormat) || r.Issues[0].Number != 1 {
		t.Fatal("重名状态键被接受")
	}
}

type blocked struct{ t *testing.T }

func (b blocked) Read([]byte) (int, error) {
	b.t.Fatal("不应读流")
	return 0, io.EOF
}

func TestBeforeReading(t *testing.T) {
	f := source("2000-02", "")
	f.Reader = blocked{t}
	ctx := context.Background()
	if _, err := szse.Read(ctx, admission.OwnInputs, f); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err := szse.Read(ctx, admission.PersonalCalendar, f, f); !errors.Is(err, szse.ErrMonth) {
		t.Fatal(err)
	}
	f.Venue = model.VenueXSHG
	if _, err := szse.Read(ctx, admission.PersonalCalendar, f); !errors.Is(err, szse.ErrFormat) {
		t.Fatal(err)
	}
}

func TestEnvelopeAndNotes(t *testing.T) {
	data := strings.Replace(fixture("2000-02", 29, 2), `"zrxh":1`, `"zrxh":1,"extra":42,"note":"合成假期"`, 1)
	read := func(header string) (szse.Result, error) {
		f := source("2000-02", "{"+header+","+data[1:])
		f.NoteField = "note"
		return szse.Read(context.Background(), admission.PersonalCalendar, f)
	}
	r, err := read(`"complete":true,"hasMore":false,"total":29`)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Calendar().Lookup("2000-02-01", asOf)
	if err != nil || d.Reason != "合成假期" || d.Status != calendar.Closed || !strings.Contains(r.Rows[0].Raw, "extra") {
		t.Fatal("附加说明丢失或被用作状态")
	}
	for _, tt := range []struct {
		header, field string
		cause         error
	}{
		{`"complete":false`, "complete", szse.ErrIncomplete},
		{`"hasMore":true`, "hasMore", szse.ErrIncomplete},
		{`"total":30`, "total", szse.ErrIncomplete},
		{`"cursor":"more"`, "envelope", szse.ErrIncomplete},
		{`"month":"2000-03"`, "month", szse.ErrMonth},
		{`"venue":"XSHG"`, "venue", szse.ErrFormat},
	} {
		bad, err := read(tt.header)
		var loc *szse.Location
		if !errors.Is(err, tt.cause) || bad.Calendar() != nil || !errors.As(err, &loc) || loc.Field != tt.field || len(bad.Headers[0]) != 1 {
			t.Errorf("外层校验错误 %s %v", tt.field, err)
		}
	}
	wrong := strings.Replace(data, `"extra":42`, `"venue":"XSHG"`, 1)
	bad, err := szse.Read(context.Background(), admission.PersonalCalendar, source("2000-02", wrong))
	if !errors.Is(err, szse.ErrFormat) || bad.Issues[0].Number != 1 || bad.Issues[0].Field != "venue" {
		t.Fatal("未定位到场所冲突行")
	}
}
