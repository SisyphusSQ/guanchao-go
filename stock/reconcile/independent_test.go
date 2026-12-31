package reconcile_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh1"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// 合成两种不同单位的映射结果，只检验离线对账契约，不使用真实行情或客户端。
func pair(t *testing.T, statuses ...calendar.Status) (reconcile.Request, stock.DailyResult, stock.DailyResult) {
	t.Helper()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600008"}
	const start model.Date = "2001-01-02"
	end, err := start.AddDays(len(statuses) - 1)
	if err != nil {
		t.Fatal(err)
	}
	span := model.DateRange{Start: start, End: end}
	info := calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "synthetic-calendar",
		Method: model.MethodCustom, Origin: model.OriginRaw, Dates: span}
	var days []calendar.Day
	for i, status := range statuses {
		if status != "" {
			d, err := start.AddDays(i)
			if err != nil {
				t.Fatal(err)
			}
			days = append(days, calendar.Day{Date: d, Status: status, Version: "calendar-v1",
				Published: model.Publication{Day: "2000-01-01", Zone: info.Zone}})
		}
	}
	cal, err := calendar.New(info, days)
	if err != nil {
		t.Fatal(err)
	}
	q := reconcile.Request{ID: id, Dates: span, AsOf: time.Date(2001, 2, 1, 0, 0, 0, 0, time.UTC), Calendar: cal}
	batch := func(source string, method model.Method, bar stock.DailyInput) stock.DailyResult {
		b, err := stock.NormalizeDaily(bar)
		if err != nil {
			t.Fatal(err)
		}
		return stock.DailyResult{Result: model.Result[stock.DailyBar]{
			Meta: model.Provenance{Source: source, Method: method, Origin: model.OriginRaw, Precision: model.PrecisionDate,
				Coverage: model.Coverage{Market: id.Market, Dates: &span}},
			Completeness: model.Complete, Records: []model.Record[stock.DailyBar]{{Value: b}},
		}}
	}
	input := stock.DailyInput{ID: id, Date: start, Status: stock.Provisional, Basis: stock.Unadjusted,
		Open: value(t, "9.10", model.UnitCurrency), High: value(t, "10", model.UnitCurrency),
		Low: value(t, "8", model.UnitCurrency), Close: value(t, "9.15", model.UnitCurrency),
		Version: moneytree.DateVersion, Lot: &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(100)},
		Volume: value(t, "11.21", model.UnitLot), Amount: value(t, "10.291001", model.UnitThousand)}
	a := batch(moneytree.Source, model.MethodOnline, input)
	input.Version, input.Lot = sh1.Version(table.XLSX, start), nil
	input.Volume, input.Amount = value(t, "1121", model.UnitShare), value(t, "10291.001", model.UnitCurrency)
	return q, a, batch(sh1.Source, model.MethodFile, input)
}

func value(t *testing.T, s string, u model.Unit) model.Value {
	t.Helper()
	c := model.CurrencyCNY
	if u == model.UnitLot || u == model.UnitShare {
		c = ""
	}
	v, err := model.ParseValue(s, u, c)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func yuan(t *testing.T, s string) model.Conversion {
	t.Helper()
	v, err := value(t, s, model.UnitCurrency).Convert(model.UnitCurrency, nil)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestIndependentSnapshot(t *testing.T) {
	q, a, b := pair(t, calendar.Open)
	b.Result.Records[0].Value.Close = yuan(t, "9.1500000000000004")
	b.Duplicates = slices.Clone(b.Result.Records)
	r, err := reconcile.IndependentDaily(q, a, b)
	if err != nil || !r.Snapshot || r.ComparedDays != 1 || r.ProvisionalDays != 1 || r.Equal != 5 || r.Excel64 != 1 ||
		r.Converted != 2 || r.Different != 0 || r.Online.Rows != 1 || r.File.Rows != 2 || r.File.Unique != 1 || r.File.Duplicates != 1 {
		t.Fatalf("快照计数 %v %v", r, err)
	}
	d := r.Days[0]
	if !d.Provisional || d.Online.Status != stock.Provisional || d.File.Status != stock.Provisional ||
		d.CalendarVersion != "calendar-v1" || r.Online.Version != moneytree.DateVersion || r.File.Version != sh1.Version(table.XLSX, d.Date) {
		t.Fatal("未保留日历、来源版本及完成状态")
	}
	c, v, m := d.Fields[3], d.Fields[4], d.Fields[5]
	if c.Verdict != reconcile.Excel64 || c.Delta.String() != "-0.0000000000000004" ||
		v.Online.Spec.Multiplier.String() != "100" || v.Online.Normalized.Number.String() != "1121" ||
		m.Online.Source.Unit != model.UnitThousand || m.Online.Normalized.Number.String() != "10291.001" || m.Delta.Sign() != 0 {
		t.Fatal("原始尾数、差额或换算证据丢失")
	}
	encoded, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	summary := fmt.Sprintf("%v %#v %s", r, r, encoded)
	for _, secret := range []string{"1121", "10291", "0000000000000004", `"Layout"`, `"Spec"`} {
		if strings.Contains(summary, secret) {
			t.Fatalf("摘要中出现原值或另一对来源的规格 %s", secret)
		}
	}
}

func TestIndependentTailIsNotTolerance(t *testing.T) {
	for _, tt := range []struct {
		online, local string
		format        table.Format
		want          reconcile.Verdict
	}{
		{"9.15", "9.150", table.XLSX, reconcile.Equal},
		{"9.123", "9.1229999999999993", table.XLSX, reconcile.Excel64},
		{"9.15", "9.15000000000000036", table.XLSX, reconcile.Excel64},
		{"9.15", "9.1500000000000004", table.CSV, reconcile.Different},
		{"9.15", "9.1500000000000003", table.XLSX, reconcile.Different},
		{"9.15", "9.1504", table.XLSX, reconcile.Different},
		{"9.1500000000000004", "9.15", table.XLSX, reconcile.Different},
	} {
		t.Run(string(tt.format)+"/"+tt.local, func(t *testing.T) {
			q, a, b := pair(t, calendar.Open)
			a.Result.Records[0].Value.Version = moneytree.OriginVersion
			a.Result.Records[0].Value.Close = yuan(t, tt.online)
			b.Result.Records[0].Value.Close = yuan(t, tt.local)
			b.Result.Records[0].Value.Version = sh1.Version(tt.format, q.Dates.Start)
			r, err := reconcile.IndependentDaily(q, a, b)
			diff := tt.want == reconcile.Different
			if (diff && !errors.Is(err, reconcile.ErrUnresolved)) || (!diff && err != nil) || r.ComparedDays != 1 ||
				r.Days[0].Fields[3].Verdict != tt.want || r.Days[0].Unresolved != diff {
				t.Fatalf("价格差异分类 %v %v", r, err)
			}
		})
	}
}

func TestIndependentNoRoundingForAmountOrVolume(t *testing.T) {
	q, a, b := pair(t, calendar.Open)
	file := &b.Result.Records[0].Value
	file.Amount = yuan(t, "10291.001000000001")
	*file.Volume.Source.Number = model.DecimalFromInt(1120)
	*file.Volume.Normalized.Number = model.DecimalFromInt(1120)
	r, err := reconcile.IndependentDaily(q, a, b)
	if !errors.Is(err, reconcile.ErrUnresolved) || r.Different != 2 || r.Excel64 != 0 || r.ComparedDays != 1 ||
		r.Days[0].Fields[4].Delta.String() != "1" || r.Days[0].Fields[5].Delta.String() != "-0.000000000001" {
		t.Fatalf("量额差异被吞掉 %v %v", r, err)
	}
}

func TestIndependentSourceAndScope(t *testing.T) {
	for _, problem := range []string{"same", "custom", "derived", "precision", "wrong_id", "out_of_range", "board", "today"} {
		t.Run(problem, func(t *testing.T) {
			q, a, b := pair(t, calendar.Open)
			want := model.ErrInvalidResult
			switch problem {
			case "same":
				b.Result.Meta.Source = moneytree.Source
			case "custom":
				a.Result.Meta.Method = model.MethodCustom
			case "derived":
				a.Result.Meta.Origin = model.OriginDerived
			case "precision":
				b.Result.Meta.Precision = model.PrecisionUnknown
			case "wrong_id":
				b.Result.Records[0].Value.ID.Code = "600009"
			case "out_of_range":
				a.Result.Records[0].Value.Date = "2001-01-03"
			case "board":
				q.ID.Code, want = "688001", model.ErrInvalidRequest
			case "today":
				q.AsOf, want = time.Date(2001, 1, 2, 12, 0, 0, 0, time.UTC), model.ErrInvalidRequest
			}
			if _, err := reconcile.IndependentDaily(q, a, b); !errors.Is(err, want) {
				t.Fatalf("未拒绝不匹配的来源或范围 %v", err)
			}
		})
	}
}

func TestIndependentInvalidFields(t *testing.T) {
	for _, field := range []string{"source", "volume", "amount", "open", "close", "basis", "status", "version", "rows"} {
		t.Run(field, func(t *testing.T) {
			q, a, b := pair(t, calendar.Open)
			rec := &a.Result.Records[0]
			switch field {
			case "source":
				rec.Meta = &b.Result.Meta
			case "volume":
				rec.Value.Volume.Spec.Multiplier = model.DecimalFromInt(10)
			case "amount":
				rec.Value.Amount.Source.Unit = model.UnitCurrency
			case "open":
				rec.Value.Open.Source.Unit = model.UnitCent
			case "close":
				rec.Value.Close.Normalized.Number = rec.Value.High.Normalized.Number
			case "basis":
				rec.Value.Basis = stock.Adjusted
			case "status":
				rec.Value.Status = stock.Final
			case "version":
				b.Result.Records[0].Value.Version = sh1.Version(table.XLSX, "2001-01-03")
			case "rows":
				a.Duplicates = slices.Clone(a.Result.Records)
				a.Duplicates[0].Value.Close = yuan(t, "9.20")
			}
			r, err := reconcile.IndependentDaily(q, a, b)
			if !errors.Is(err, reconcile.ErrUnresolved) || r.UnresolvedDays != 1 || r.ComparedDays != 0 {
				t.Fatalf("错误证据被采信 %v %v", r, err)
			}
			issues := slices.Concat(r.Days[0].Online.Issues, r.Days[0].File.Issues)
			if !slices.ContainsFunc(issues, func(i reconcile.Issue) bool { return i.Field == field }) {
				t.Fatalf("未定位到 %s %v", field, issues)
			}
		})
	}
}

func TestIndependentDuplicateMetadata(t *testing.T) {
	q, a, b := pair(t, calendar.Open)
	a.Duplicates = slices.Clone(a.Result.Records)
	a.Duplicates[0].Value.Version = moneytree.OriginVersion
	a.Duplicates[0].Value.Status = stock.Final
	r, err := reconcile.IndependentDaily(q, a, b)
	if !errors.Is(err, reconcile.ErrUnresolved) || r.Online.Rows != 2 || r.Online.Version != "" {
		t.Fatalf("不一致的重复行仍汇总成一个版本 %v %v", r, err)
	}
	d := r.Days[0].Online
	if d.Version != "" || d.Status != "" || !slices.Contains(d.Issues, reconcile.Issue{Field: "rows", Reason: "duplicate_changed"}) {
		t.Fatal("重复行差异和交易日摘要不一致")
	}
}

func TestIndependentCalendarAndIncompletePage(t *testing.T) {
	q, a, b := pair(t, calendar.Open, calendar.Open, calendar.Holiday, calendar.Open, calendar.Open, "")
	q.Halted = map[model.Date]string{"2001-01-05": "synthetic-halt"}
	unread := model.DateRange{Start: "2001-01-06", End: "2001-01-06"}
	a.Result.Completeness = model.Partial
	a.Result.Failures = []model.Failure{{Instrument: &q.ID, Object: "unread", Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated),
		Coverage: model.Coverage{Market: q.ID.Market, Dates: &unread}}}
	b.Result.Meta.Coverage.Dates = &model.DateRange{Start: q.Dates.Start, End: "2001-01-05"}
	r, err := reconcile.IndependentDaily(q, a, b)
	if !errors.Is(err, reconcile.ErrUnresolved) || !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrPartial) ||
		r.ComparedDays != 1 || r.ExpectedDays != 3 || r.OpenDays != 4 || r.UnknownDays != 1 || r.UnresolvedDays != 3 {
		t.Fatalf("日期分类 %v %v", r, err)
	}
	d := r.Days
	if !d[1].Online.Missing || !d[1].File.Missing || d[2].Expected || d[2].Status != calendar.Holiday ||
		d[3].Expected || d[3].Halt == "" || !d[4].Online.Affected || !d[4].File.Affected || !errors.Is(d[5].CalendarError, calendar.ErrGap) {
		t.Fatal("没有区分双侧缺行、休市、停牌、漏页、覆盖外和未知安排")
	}
}

func TestIndependentRequiresOpenEvidence(t *testing.T) {
	for _, status := range []calendar.Status{"", calendar.Closed} {
		q, a, b := pair(t, status)
		r, err := reconcile.IndependentDaily(q, a, b)
		if !errors.Is(err, reconcile.ErrUnresolved) || r.ComparedDays != 0 ||
			r.Days[0].Unexpected != (status == calendar.Closed) || (r.Days[0].CalendarError != nil) != (status == "") {
			t.Fatalf("不能由报价推断开市 %v %v", r, err)
		}
	}
}

func TestIndependentFileFailures(t *testing.T) {
	const header = "HEAD:v1,2001/01/03 01:02:03\n"
	const row = "600008,20010102,9,9.10,10,8,9.15,1121,10291.001,0,0,0,9.18,241,20010102\n"
	for _, tt := range []struct {
		name, body string
		cause      error
		field      string
	}{
		{"conflict", row + strings.Replace(row, "9.15", "9.20", 1), stock.ErrConflict, ""},
		{"post", strings.Replace(row, ",0,0,0,", ",0,1,0,", 1), sh1.ErrPostMarket, "post_volume"},
		{"bad", strings.Replace(row, "9.15", "broken", 1), model.ErrParse, "close"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q, a, _ := pair(t, calendar.Open)
			c := guanchao.NewClient()
			_, err := sh1.Register(c, sh1.Input{Reader: strings.NewReader(header + tt.body), Day: q.Dates.Start, Format: table.CSV})
			if err != nil {
				t.Fatal(err)
			}
			sel := guanchao.Selection{Source: sh1.Source, Method: model.MethodFile, Use: admission.PersonalResearch}
			b, err := stock.QueryDaily(context.Background(), c, sel, stock.DailyRequest{ID: q.ID, Dates: q.Dates})
			if !errors.Is(err, tt.cause) {
				t.Fatal(err)
			}
			r, err := reconcile.IndependentDaily(q, a, b)
			if !errors.Is(err, reconcile.ErrUnresolved) || !errors.Is(err, tt.cause) || r.ComparedDays != 0 ||
				!r.Days[0].File.Affected || r.Days[0].Date != q.Dates.Start {
				t.Fatalf("未保留文件失败 %v %v", r, err)
			}
			if tt.field != "" {
				var loc *sh1.Location
				if !errors.As(err, &loc) || loc.Row != 2 || loc.Field != tt.field {
					t.Fatalf("文件坏行位置丢失 %v", loc)
				}
			} else if r.Days[0].File.Missing || r.File.ConflictDays != 1 || r.File.Rows != 2 || len(r.Days[0].File.Conflicts) != 2 ||
				r.File.Version != sh1.Version(table.CSV, q.Dates.Start) {
				t.Fatal("冲突日期被误记为缺行或已匹配")
			}
		})
	}
}
