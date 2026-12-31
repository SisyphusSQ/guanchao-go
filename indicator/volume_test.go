package indicator_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/indicator"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 合成日历在第二个自然日休市，其他日两段开市，下午的开场时间逐日变化。
func minutes(t *testing.T, volumes [][3]int64) ([]stock.Bar, *calendar.Calendar, time.Time) {
	t.Helper()
	zone := time.FixedZone("CST", 8*3600)
	var bars []stock.Bar
	var days []calendar.Day
	for j := 0; j <= len(volumes); j++ {
		start := time.Date(2000, 1, 1+j, 11, 28, 0, 0, zone)
		date := model.Date(start.Format(time.DateOnly))
		d := calendar.Day{Date: date, Status: calendar.Open, Published: model.Publication{Day: "1999-11-01", Zone: "Asia/Shanghai"}}
		if j == 1 {
			d.Status = calendar.Holiday
			days = append(days, d)
			continue
		}
		pm := start.Add(time.Duration(92+j%5) * time.Minute)
		d.Sessions = []calendar.Session{
			{Kind: calendar.Continuous, Period: model.TimeRange{Start: start, End: start.Add(2 * time.Minute)}},
			{Kind: calendar.Continuous, Period: model.TimeRange{Start: pm, End: pm.Add(time.Minute)}},
		}
		days = append(days, d)
		for k, at := range []time.Time{start, start.Add(time.Minute), pm} {
			v := volumes[len(bars)/3][k]
			bars = append(bars, stock.Bar{
				DailyBar: stock.DailyBar{ID: id, Date: date, Basis: stock.Unadjusted, Status: stock.Final, Volume: shares(v)},
				Period:   stock.Minute1, Window: stock.Window{Dates: model.DateRange{Start: date, End: date},
					Times: &model.TimeRange{Start: at, End: at.Add(time.Minute)}},
			})
		}
	}
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "example", Method: model.MethodCustom, Origin: model.OriginRaw,
		Dates: model.DateRange{Start: days[0].Date, End: days[len(days)-1].Date}}, days)
	if err != nil {
		t.Fatal(err)
	}
	return bars, cal, bars[len(bars)-1].Window.Times.End
}

func TestVolumeRatio(t *testing.T) {
	b, cal, asOf := minutes(t, [][3]int64{{10, 20, 30}, {20, 20, 40}, {0, 35, 70}, {10, 5, 5}})
	w, g, missing := indicator.Warmup, indicator.Gap, indicator.NoBaseline
	ratio := func(input []stock.Bar) indicator.Line {
		return must(indicator.VolumeRatio(context.Background(), input, 2, cal, asOf))
	}
	expect(t, "分场量比", ratio(b), w, w, w, w, w, w, 0., 1., 1.5, 1., 0.4, 40./185)
	expect(t, "整日缺失", ratio(append(b[:3:3], b[6:]...)), w, w, w, missing, missing, missing, missing, missing, missing)
	expect(t, "缺中间段", ratio(append(b[:4:4], b[5:]...)), w, w, w, w, g, 0., missing, missing, 1., missing, missing)
	r := must(indicator.VolumeRatio(context.Background(), b, 2, cal, asOf.Add(-time.Second)))
	check(t, "尚未结束", 11, r.Values[11], g)
	b[3].Volume = shares(0)
	b[0].Volume = shares(0)
	check(t, "历史均量零", 6, ratio(b).Values[6], indicator.ZeroDenominator)
	b[3].Volume = model.Conversion{}
	check(t, "缺量", 6, ratio(b).Values[6], missing)
	b[1].Window.Times = b[0].Window.Times
	if _, err := indicator.VolumeRatio(context.Background(), b, 2, cal, asOf); !errors.Is(err, stock.ErrBarAlignment) {
		t.Fatal(err)
	}
	if _, err := indicator.VolumeRatio(context.Background(), daily(t, 10), 2, cal, asOf); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}

func TestVolumeLongReference(t *testing.T) {
	const n = 17
	var raw [][3]int64
	for i := range 501 {
		raw = append(raw, [3]int64{int64(i % 23), int64(i * i % 43), int64(i * 7 % 101)})
	}
	b, cal, asOf := minutes(t, raw)
	before, _, _ := minutes(t, raw)
	calc := func(b []stock.Bar) []indicator.Value {
		return must(indicator.VolumeRatio(context.Background(), b, n, cal, asOf)).Values
	}
	got, prefix := calc(b), calc(b[:179])
	if !reflect.DeepEqual(got, calc(b)) || !reflect.DeepEqual(prefix, got[:179]) || !reflect.DeepEqual(before, b) {
		t.Fatal("量比复算、输入或前缀发生变化")
	}
	for day, volumes := range raw {
		var current int64
		for k, v := range volumes {
			i := day*3 + k
			if day < n {
				check(t, "量比", i, got[i], indicator.Warmup)
				continue
			}
			current += v
			var sum int64
			for _, prev := range raw[day-n : day] {
				for _, x := range prev[:k+1] {
					sum += x
				}
			}
			check(t, "量比", i, got[i], float64(n*current)/float64(sum))
		}
	}
}

func TestMinuteShortTail(t *testing.T) {
	b, cal, asOf := minutes(t, [][3]int64{{2, 3, 5}, {4, 6, 10}})
	// 每段不足 5 分钟，短尾可按实际交易时长对齐量比，不能混入等长价格窗口。
	var short []stock.Bar
	for i := 0; i < len(b); i += 3 {
		am, pm := b[i], b[i+2]
		am.Window.Times.End = b[i+1].Window.Times.End
		am.Volume = pm.Volume
		short = append(short, am, pm)
	}
	for i := range short {
		short[i].Period = stock.Minute5
		short[i].Window.Short = true
		short[i].Close = amount(10)
	}
	w, g := indicator.Warmup, indicator.Gap
	expect(t, "短尾量比", must(indicator.VolumeRatio(context.Background(), short, 1, cal, asOf)), w, w, 2., 2.)
	expect(t, "短尾均线", must(indicator.MA(short, 1)), g, g, g, g)
	short[1].Window.Short = false
	if _, err := indicator.MA(short, 2); !errors.Is(err, stock.ErrBarAlignment) {
		t.Fatalf("错误的周期时长 %v", err)
	}
}
