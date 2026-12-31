package main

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
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
	"github.com/SisyphusSQ/guanchao-go/v2/tdx"
)

// 只在双重准入仍关闭时执行，后续放行须另行配置并人工验收。
func TestLiveChecksBothBeforeIO(t *testing.T) {
	p := personal()
	p.Path = "must-not-open.day"
	p.Token = func(context.Context) (string, error) { t.Fatal("意外读取凭据"); return "", nil }
	r, err := live(context.Background(), p)
	if !errors.Is(err, admission.ErrPending) || len(r.Days) != 0 || !strings.Contains(err.Error(), "tdx:") || !strings.Contains(err.Error(), "longbridge:") {
		t.Fatalf("双方待核时不得继续，需检查准入是否变化: %v", err)
	}
}

func TestPrecisionAndUnits(t *testing.T) {
	r, err := demo(context.Background())
	if err != nil || len(r.Days) != 1 || r.ComparedDays != 1 || r.Equal != 5 || r.Binary32 != 1 || r.Different != 0 {
		t.Fatalf("合成对照: %v %v", r, err)
	}
	d := r.Days[0]
	if len(d.Fields) != 6 || d.Fields[4].Online.Spec.Multiplier.String() != "200" ||
		d.Fields[4].Online.Normalized.Number.String() != "1677800" || d.Fields[5].Verdict != reconcile.Binary32 ||
		d.Records[0].Raw.AmountBits != 0x4b800000 || r.Online.Meta.Method != model.MethodCustom || r.File.Meta.Method != model.MethodCustom {
		t.Fatal("缺少逐字段换算或文件原始精度依据")
	}
	encoded, err := json.Marshal(r)
	view := fmt.Sprintf("%v %#v %s", r, r, encoded)
	if err != nil || strings.Contains(view, "16777") || strings.Contains(view, "16778") {
		t.Fatal("公开摘要不得包括成交额或成交量")
	}
	// 只比舍入中点多 10^-18。经过 float64 会将它误判为中点。
	q, o, f, err := synthetic(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	text := "16777217.000000000000000001"
	v, err := model.ParseValue(text, model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		t.Fatal(err)
	}
	o.Raw[0].Turnover = text
	o.Bars.Result.Records[0].Value.Amount = model.Conversion{Source: v, Normalized: v}
	r, err = reconcile.Daily(q, o, f)
	if !errors.Is(err, reconcile.ErrUnresolved) || r.Binary32 != 0 || r.Different != 1 || r.Days[0].Fields[5].Verdict != reconcile.Different {
		t.Fatalf("高于中点的实差被掩盖: %v %v", r, err)
	}
}

func TestRejectInvalidEvidence(t *testing.T) {
	for _, field := range []string{"date", "timestamp", "basis", "status", "version", "volume", "amount", "open", "currency", "missing_raw", "file_mapping", "source"} {
		t.Run(field, func(t *testing.T) {
			q, o, f, err := synthetic(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			bar := &o.Bars.Result.Records[0].Value
			want := field
			switch field {
			case "date":
				f.Raw.Records[0].Value.Raw.Date++
			case "timestamp":
				o.Raw[0].Timestamp = "0"
			case "basis":
				bar.Basis = stock.Adjusted
			case "status":
				bar.Status = stock.Provisional
			case "version":
				f.Version = "other"
			case "volume":
				o.Spec.SharesPerLot = 100
			case "amount":
				f.Raw.Records[0].Value.Raw.AmountBits++
			case "open":
				bar.Open.Normalized.Number = bar.High.Normalized.Number
			case "currency":
				for _, v := range []*model.Conversion{&bar.Open, &bar.High, &bar.Low, &bar.Close, &bar.Amount} {
					v.Source.Currency = model.CurrencyUSD
					v.Normalized.Currency = model.CurrencyUSD
				}
				want = "open"
			case "missing_raw":
				o.Raw = nil
				want = "rows"
			case "file_mapping":
				f.Raw.Records[0].Value.Input.Close.Unit = model.UnitCurrency
				want = "close"
			case "source":
				f.Raw.Records[0].Meta = &o.Bars.Result.Meta
			}
			r, err := reconcile.Daily(q, o, f)
			if !errors.Is(err, reconcile.ErrUnresolved) || r.ComparedDays != 0 || len(r.Days) != 1 {
				t.Fatalf("错误证据被采信: %v %v", r, err)
			}
			day := r.Days[0]
			issues := slices.Concat(day.Online.Issues, day.File.Issues)
			if day.Date != q.Dates.Start || !slices.ContainsFunc(issues, func(i reconcile.Issue) bool { return i.Field == want }) {
				t.Fatalf("未定位到 %s: %v", want, issues)
			}
		})
	}
}

func TestTradingDaysAndFailures(t *testing.T) {
	q, o, f, err := synthetic(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	q.Dates.End = "2000-02-07"
	o.Spec.FinalDates = q.Dates
	info := q.Calendar.Info()
	info.Dates = q.Dates
	var days []calendar.Day
	for i, status := range []calendar.Status{calendar.Open, calendar.Open, calendar.Holiday, calendar.Open, calendar.Open, calendar.Open} {
		date, err := q.Dates.Start.AddDays(i)
		if err != nil {
			t.Fatal(err)
		}
		days = append(days, calendar.Day{Status: status, Date: date, Version: "synth", Published: model.Publication{Day: "2000-01-01", Zone: info.Zone}})
	}
	q.Calendar, err = calendar.New(info, days)
	if err != nil {
		t.Fatal(err)
	}
	q.Halted = map[model.Date]string{"2000-02-04": "synthetic-halt"}
	o.Bars.Result.Meta.Coverage.Dates = &q.Dates
	f.Raw.Meta.Coverage.Dates = &q.Dates
	f.Bars.Result.Meta.Coverage.Dates = &q.Dates
	unread := model.DateRange{Start: "2000-02-06", End: "2000-02-07"}
	o.Bars.Result.Completeness = model.Partial
	o.Bars.Result.Failures = []model.Failure{{Object: "unread", Coverage: model.Coverage{Market: q.ID.Market, Dates: &unread},
		Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)}}
	bad := model.DateRange{Start: "2000-02-05", End: "2000-02-05"}
	f.Raw.Completeness = model.Partial
	f.Raw.Failures = []model.Failure{{Object: "close", Coverage: model.Coverage{Market: q.ID.Market, Dates: &bad},
		Err: model.NewError(model.ErrData, &tdx.Location{Member: 1, Record: 2, Offset: 32, Field: "close"})}}
	r, err := reconcile.Daily(q, o, f)
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, reconcile.ErrUnresolved) || r.ExpectedDays != 4 || r.UnknownDays != 1 ||
		r.OpenDays != 5 || r.ComparedDays != 1 || r.UnresolvedDays != 4 || len(r.Days) != 7 {
		t.Fatalf("缺页和文件异常: %v %v", r, err)
	}
	d := r.Days
	var loc *tdx.Location
	if !d[1].Online.Missing || !d[1].File.Missing || len(d[1].Fields) != 0 || d[2].Expected || d[2].Status != calendar.Holiday ||
		d[3].Expected || d[3].Halt == "" || !d[4].File.Affected || !errors.As(err, &loc) || loc.Record != 2 || loc.Field != "close" ||
		d[4].Online.Affected || !d[5].Online.Affected || !errors.Is(d[6].CalendarError, calendar.ErrGap) {
		t.Fatal("缺行、休市、停牌、损坏、未读取范围、日历未知未分开定位")
	}
}

func TestConflictAndDuplicate(t *testing.T) {
	ctx := context.Background()
	q, o, f, err := synthetic(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a := f.Raw.Records[0]
	b := a
	b.Value.Number, b.Value.Offset = 2, 32
	f.Raw.Records = append(f.Raw.Records, b)
	f.Bars, err = own(ctx, q, f.Bars.Result.Meta.Source, a.Value.Input, b.Value.Input)
	if err != nil {
		t.Fatal(err)
	}
	r, err := reconcile.Daily(q, o, f)
	if err != nil || r.File.Duplicates != 1 || r.File.Rows != 2 || r.File.Unique != 1 || r.ComparedDays != 1 {
		t.Fatalf("重复行: %v %v", r, err)
	}
	c := b
	c.Value.Number, c.Value.Offset = 3, 64
	c.Value.Raw.Close = 1050
	n := model.DecimalFromInt(1050)
	c.Value.Input.Close.Number = &n
	f.Raw.Records = append(f.Raw.Records, c)
	f.Bars, err = own(ctx, q, f.Bars.Result.Meta.Source, a.Value.Input, b.Value.Input, c.Value.Input)
	if !errors.Is(err, stock.ErrConflict) {
		t.Fatal(err)
	}
	r, err = reconcile.Daily(q, o, f)
	if !errors.Is(err, stock.ErrConflict) || r.ComparedDays != 0 || r.File.Duplicates != 1 ||
		len(r.Days[0].File.Conflicts) != 2 || r.Days[0].File.Missing || len(r.Days[0].Records) != 3 {
		t.Fatalf("重复和冲突不可相互覆盖: %v %v", r, err)
	}
}

func TestHistoricalScope(t *testing.T) {
	q, o, f, err := synthetic(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	q.AsOf = time.Date(2000, 2, 1, 6, 0, 0, 0, time.UTC)
	if _, err := reconcile.Daily(q, o, f); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("接受了未结束的自然日")
	}
	q.AsOf = q.AsOf.Add(24 * time.Hour)
	o.Bars.Result.Records[0].Value.ID.Code = "000009"
	if _, err := reconcile.Daily(q, o, f); !errors.Is(err, model.ErrInvalidResult) {
		t.Fatal("接受了其他证券")
	}
}

// 成交额精度只作用于该字段，价格相差不足一分也必须列出实差。
func TestScaledAmountAndPriceDifference(t *testing.T) {
	q, o, f, err := synthetic(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	o.Spec.AmountUnit = model.UnitTenThousand
	o.Raw[0].Turnover = "1677.7216"
	o.Raw[0].Open = "10.0001"
	money := func(text string, unit model.Unit) model.Conversion {
		v, err := model.ParseValue(text, unit, model.CurrencyCNY)
		if err != nil {
			t.Fatal(err)
		}
		converted, err := v.Convert(model.UnitCurrency, nil)
		if err != nil {
			t.Fatal(err)
		}
		return converted
	}
	b := &o.Bars.Result.Records[0].Value
	b.Open = money(o.Raw[0].Open, model.UnitCurrency)
	b.Amount = money(o.Raw[0].Turnover, model.UnitTenThousand)
	r, err := reconcile.Daily(q, o, f)
	if !errors.Is(err, reconcile.ErrUnresolved) || r.Different != 1 || r.Converted != 6 || r.Equal != 5 ||
		r.Days[0].Fields[0].Verdict != reconcile.Different || r.Days[0].Fields[5].Verdict != reconcile.Equal {
		t.Fatalf("缩放后相等的金额不应掩盖价格差异: %v %v", r, err)
	}
}
