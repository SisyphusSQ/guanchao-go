package signal_test

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/equity"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
	"github.com/SisyphusSQ/guanchao-go/signal"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

func limitMust[T any](x T, err error) T {
	if err != nil {
		panic(err)
	}
	return x
}

func limitID(venue model.Venue, code string) model.InstrumentID {
	return model.InstrumentID{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Code: code}
}
func limitValue(s string, cur model.Currency) *model.Value {
	v := limitMust(model.ParseValue(s, model.UnitCurrency, cur))
	return &v
}
func limitQuery(id model.InstrumentID, start model.Date, days ...calendar.Status) signal.LimitQuery {
	var rows []calendar.Day
	for i, status := range days {
		rows = append(rows, calendar.Day{Date: limitMust(start.AddDays(i)), Status: status, Version: "cal1", Published: model.Publication{Day: "2022-01-01", Zone: "Asia/Shanghai"}})
	}
	dates := model.DateRange{Start: start, End: rows[len(rows)-1].Date}
	cal := limitMust(calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Dates: dates, Zone: "Asia/Shanghai", Source: "local-cal", Method: model.MethodCustom, Origin: model.OriginRaw}, rows))
	return signal.LimitQuery{IDs: []model.InstrumentID{id}, Calendar: cal, Dates: dates, AsOf: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		Rules: signal.CNLimitRules(), Policy: signal.LimitHaltBreak}
}

func limitRow(id model.InstrumentID, d model.Date, base, close string) signal.LimitInput {
	return signal.LimitInput{ID: id, Date: d, Trading: security.NoHalt,
		Profile:  signal.LimitProfile{Class: equity.AShare, Board: signal.LimitMain, Risk: security.NoWarning, Stage: signal.LimitRegular},
		Evidence: signal.LimitEvidence{Reference: "synthetic", Version: "v1", Published: model.Publication{Day: d, Zone: "Asia/Shanghai"}},
		Base:     limitValue(base, model.CurrencyCNY), FinalClose: limitValue(close, model.CurrencyCNY)}
}

func TestLimitRules(t *testing.T) {
	cases := []struct {
		name               string
		venue              model.Venue
		board              signal.LimitBoard
		stage              signal.LimitStage
		risk               security.Risk
		day                model.Date
		currency           model.Currency
		base, upper, lower string
	}{
		{"沪市警示旧规", model.VenueXSHG, signal.LimitMain, signal.LimitRegular, security.OtherWarning, "2026-07-03", model.CurrencyCNY, "10", "10.50", "9.50"},
		{"沪市警示新规", model.VenueXSHG, signal.LimitMain, signal.LimitRegular, security.OtherWarning, "2026-07-06", model.CurrencyCNY, "10", "11.00", "9.00"},
		{"深市双警示旧规", model.VenueXSHE, signal.LimitMain, signal.LimitRegular, security.BothWarnings, "2026-07-03", model.CurrencyCNY, "10", "10.50", "9.50"},
		{"深市双警示新规", model.VenueXSHE, signal.LimitMain, signal.LimitRegular, security.BothWarnings, "2026-07-06", model.CurrencyCNY, "10", "11.00", "9.00"},
		{"沪市低价", model.VenueXSHG, signal.LimitMain, signal.LimitRegular, security.NoWarning, "2025-01-02", model.CurrencyCNY, "0.01", "0.02", "0.01"},
		{"半档四舍五入", model.VenueXSHE, signal.LimitMain, signal.LimitRegular, security.NoWarning, "2025-01-02", model.CurrencyCNY, "10.05", "11.06", "9.05"},
		{"沪市B股", model.VenueXSHG, signal.LimitMain, signal.LimitRegular, security.NoWarning, "2025-01-02", model.CurrencyUSD, "1.005", "1.106", "0.905"},
		{"深市B股", model.VenueXSHE, signal.LimitMain, signal.LimitRegular, security.NoWarning, "2025-01-02", model.CurrencyHKD, "1.05", "1.16", "0.95"},
		{"创业板退市风险", model.VenueXSHE, signal.LimitChiNext, signal.LimitRegular, security.DelistingWarning, "2025-01-02", model.CurrencyCNY, "10", "12.00", "8.00"},
		{"科创板整理期", model.VenueXSHG, signal.LimitSTAR, signal.LimitDelisting, security.NoWarning, "2025-01-02", model.CurrencyCNY, "10", "12.00", "8.00"},
		{"北交所第二至五日", model.VenueBJSE, signal.LimitBeijing, signal.LimitIPO2To5, security.NoWarning, "2025-01-02", model.CurrencyCNY, "10", "13.00", "7.00"},
		{"北交所首日", model.VenueBJSE, signal.LimitBeijing, signal.LimitIPOFirst, security.NoWarning, "2026-07-06", model.CurrencyCNY, "10", "", ""},
		{"创业板首五日", model.VenueXSHE, signal.LimitChiNext, signal.LimitIPO2To5, security.NoWarning, "2026-07-06", model.CurrencyCNY, "10", "", ""},
		{"整理期首日", model.VenueXSHG, signal.LimitMain, signal.LimitDelistFirst, security.DelistingWarning, "2026-07-06", model.CurrencyCNY, "10", "", ""},
		{"重新上市", model.VenueXSHE, signal.LimitMain, signal.LimitRelistFirst, security.NoWarning, "2026-07-06", model.CurrencyCNY, "10", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := limitID(tc.venue, "TEST")
			q := limitQuery(id, tc.day, calendar.Open)
			row := limitRow(id, tc.day, tc.base, tc.base)
			row.Profile.Board, row.Profile.Stage, row.Profile.Risk = tc.board, tc.stage, tc.risk
			if tc.currency != model.CurrencyCNY {
				row.Profile.Class = equity.BShare
			}
			row.Base.Currency, row.FinalClose.Currency = tc.currency, tc.currency
			q.Inputs = []signal.LimitInput{row}
			r := limitMust(signal.AnalyzeLimits(context.Background(), q))
			d := r.Result.Records[0].Value
			if d.Rule == nil || d.Rule.Evidence.Version == "" || d.Upper.Path != nil || d.Upper.Touched != nil {
				t.Fatal(d)
			}
			if tc.upper == "" {
				if d.Status != signal.LimitUnrestricted || d.Upper.AtClose != nil || d.Lower.Price != nil || r.Stats[0].Unrestricted != 1 {
					t.Fatal(d)
				}
			} else if d.Upper.Price.String() != tc.upper || d.Lower.Price.String() != tc.lower || d.Lower.Origin != model.OriginDerived {
				t.Fatal(d.Upper, d.Lower)
			}
		})
	}
}

func reportedLimitQuote(t *testing.T, reported stock.QuoteInput, at time.Time) *stock.Quote {
	t.Helper()
	rows := stock.QuoteSet{Venue: reported.ID.Venue, Rows: []stock.QuoteObservation{{QuoteInput: reported}}}
	source := limitMust(stock.NewQuoteSource("synthetic", reported.Date, "q1", 1, rows))
	client := guanchao.NewClient()
	if err := source.Register(client); err != nil {
		t.Fatal(err)
	}
	window := stock.QuoteWindow{Day: reported.Date, Version: "q1", AsOf: at}
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	got := limitMust(stock.QueryQuote(context.Background(), client, sel, reported.ID, window))
	return got.Venues[0].Items[0].Quote
}

func TestLimitReported(t *testing.T) {
	id := limitID(model.VenueXSHG, "AA")
	q := limitQuery(id, "2026-07-06", calendar.Open)
	in := limitRow(id, q.Dates.Start, "10", "10.98")
	reported := stock.QuoteInput{ID: id, Date: in.Date, Basis: stock.Unadjusted, Fields: stock.QuoteFields[model.Value]{Last: limitValue("10.37", model.CurrencyCNY), UpperLimit: limitValue("10.98", model.CurrencyCNY)}}
	in.Quote = reportedLimitQuote(t, reported, time.Date(2026, 7, 6, 7, 0, 0, 0, time.UTC))
	q.Inputs = []signal.LimitInput{in}
	d := limitMust(signal.AnalyzeLimits(context.Background(), q)).Result.Records[0].Value
	if d.QuoteVersion != "q1" || d.Upper.Calculated.String() != "11.00" || d.Upper.Reported.String() != "10.98" || d.Upper.Origin != model.OriginRaw ||
		!*d.Upper.AtClose || d.Upper.Touched != nil || d.Lower.Origin != model.OriginDerived {
		t.Fatal(d)
	}
	q.Inputs[0].FinalClose = nil
	partial, err := signal.AnalyzeLimits(context.Background(), q)
	raw := partial.Result.Records[0].Value.Upper
	if !errors.Is(err, signal.ErrLimitPrice) || raw.Reported == nil || raw.Reported.String() != "10.98" || raw.AtClose != nil || raw.Path != nil {
		t.Fatal("缺收盘价时须保留实报限价，不能使用最新价替代收盘", raw, err)
	}
}

func TestLimitEvidence(t *testing.T) {
	id := limitID(model.VenueXSHE, "AA")
	for _, tc := range []struct {
		name   string
		change func(*signal.LimitQuery)
		want   error
	}{
		{"缺参考价", func(q *signal.LimitQuery) { q.Inputs[0].Base = nil }, signal.ErrLimitPrice},
		{"无规则", func(q *signal.LimitQuery) { q.Rules = nil }, signal.ErrLimitRule},
		{"规则重叠", func(q *signal.LimitQuery) { q.Rules = append(q.Rules, q.Rules...) }, signal.ErrLimitConflict},
		{"未公开规则", func(q *signal.LimitQuery) {
			for i := range q.Rules {
				q.Rules[i].Evidence.Published.Day = "2027-01-01"
			}
		}, signal.ErrLimitRule},
		{"当天资料时间不明", func(q *signal.LimitQuery) { q.Inputs[0].Evidence.Published.Day = "2026-12-31" }, model.ErrTimeUncertain},
		{"更正尚未发布", func(q *signal.LimitQuery) { q.Inputs[0].Evidence.Published.Day = "2027-01-01" }, model.ErrNotCovered},
		{"非整档收盘", func(q *signal.LimitQuery) { q.Inputs[0].FinalClose = limitValue("10.999", model.CurrencyCNY) }, model.ErrData},
		{"超出上限", func(q *signal.LimitQuery) { q.Inputs[0].FinalClose = limitValue("11.01", model.CurrencyCNY) }, model.ErrData},
		{"警示未知", func(q *signal.LimitQuery) { q.Inputs[0].Profile.Risk = "" }, signal.ErrLimitRule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := limitQuery(id, "2026-07-06", calendar.Open)
			q.Inputs = []signal.LimitInput{limitRow(id, q.Dates.Start, "10", "11")}
			tc.change(&q)
			out, err := signal.AnalyzeLimits(context.Background(), q)
			if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || out.Stats[0].Unknown != 1 {
				t.Fatal(err, out)
			}
			if d := out.Result.Records[0].Value; d.Upper.AtClose != nil || d.Upper.Path != nil || d.Lower.Streak != nil {
				t.Fatal(d)
			}
			if _, err := json.Marshal(out); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLimitStreakAndPool(t *testing.T) {
	ctx := context.Background()
	id := limitID(model.VenueXSHE, "AA")
	q := limitQuery(id, "2026-07-02", calendar.Open, calendar.Open, calendar.Holiday, calendar.Weekend, calendar.Open, calendar.Open)
	for _, code := range []string{"BB", "CC", "DD", "EE"} {
		q.IDs = append(q.IDs, limitID(id.Venue, code))
	}
	for i, v := range q.IDs {
		q.Inputs = append(q.Inputs, limitRow(v, "2026-07-02", "10", "10"), limitRow(v, "2026-07-03", "10", "11"))
		// A 继续涨停，B 跌停，C 平收，D 停牌，E 缺报。次日 D 复牌，E 恢复上报。
		if i < 3 {
			q.Inputs = append(q.Inputs, limitRow(v, "2026-07-06", "11", []string{"12.10", "9.90", "11"}[i]))
		} else if i == 3 {
			halt := limitRow(v, "2026-07-06", "11", "11")
			halt.Trading, halt.Base, halt.FinalClose = security.Halted, nil, nil
			q.Inputs = append(q.Inputs, halt)
		}
		next := limitRow(v, "2026-07-07", "11", "12.10")
		if i == 0 {
			next = limitRow(v, next.Date, "12.10", "13.31")
		}
		if i == 1 {
			next = limitRow(v, next.Date, "9.90", "8.91")
		}
		if i == 3 {
			next.Trading = security.Resumed
		}
		q.Inputs = append(q.Inputs, next)
	}
	r, err := signal.AnalyzeLimits(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || len(r.Stats) != 4 || len(r.Result.Records) != 20 {
		t.Fatal(err, r.Stats)
	}
	s := r.Stats[2]
	p := s.Yesterday
	if p.Date != "2026-07-03" || len(p.Members) != 5 || p.Denominator != 3 || p.Positive != 1 || p.Negative != 1 || p.Unchanged != 1 ||
		p.Missing != 1 || p.Halted != 1 || p.Mean.Sign() != 0 || s.Unknown != 1 || s.Classified != 3 || s.UpperCloses != 1 || s.LowerCloses != 1 {
		t.Fatal(s, p)
	}
	if n, total, rate := p.Advancement(); n != 1 || total != 3 || rate == nil || rate.Cmp(big.NewRat(1, 3)) != 0 {
		t.Fatal("晋级分母不能包含停牌或缺报", n, total, rate)
	}
	if p.Members[0].Return.Cmp(big.NewRat(1, 10)) != 0 || p.Members[3].Return != nil || p.Members[4].Return != nil {
		t.Fatal(p.Members)
	}
	if r.Stats[3].Yesterday.PriorUnknown != 1 || len(r.Stats[3].Yesterday.Members) != 1 || r.Stats[0].Yesterday != nil {
		t.Fatal(r.Stats)
	}
	if *r.Result.Records[15].Value.Upper.Streak != (signal.Streak{Days: 3, Exact: true}) || r.Result.Records[16].Value.Lower.Streak.Days != 2 ||
		*r.Result.Records[18].Value.Upper.Streak != (signal.Streak{Days: 1, Exact: true}) || *r.Result.Records[19].Value.Upper.Streak != (signal.Streak{Days: 1}) {
		t.Fatal("连板和缺口边界错误")
	}
	q.Policy = signal.LimitHaltSkip
	skipped, err := signal.AnalyzeLimits(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || skipped.Result.Records[18].Value.Upper.Streak.Days != 2 || skipped.Result.Records[19].Value.Upper.Streak.Days != 1 ||
		!reflect.DeepEqual(skipped.Stats, r.Stats) {
		t.Fatal("跳过停牌不能跳过缺报或改变昨日池")
	}
	q.Dates.End = "2026-07-06"
	var inputs []signal.LimitInput
	for _, in := range q.Inputs {
		if in.Date <= q.Dates.End {
			inputs = append(inputs, in)
		}
	}
	q.Inputs = inputs
	prefix, err := signal.AnalyzeLimits(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !reflect.DeepEqual(skipped.Stats[:3], prefix.Stats) || !reflect.DeepEqual(skipped.Result.Records[:15], prefix.Result.Records) {
		t.Fatal("追加日期改变了前缀")
	}
}

func TestLimitHaltDenominator(t *testing.T) {
	id := limitID(model.VenueXSHG, "AA")
	q := limitQuery(id, "2026-07-06", calendar.Open, calendar.Open)
	first := limitRow(id, q.Dates.Start, "10", "11")
	halt := limitRow(id, q.Dates.End, "11", "11")
	halt.Trading, halt.Base, halt.FinalClose = security.Halted, nil, nil
	q.Inputs = []signal.LimitInput{first, halt}
	r := limitMust(signal.AnalyzeLimits(context.Background(), q))
	if n, total, rate := r.Stats[1].Yesterday.Advancement(); n != 0 || total != 0 || rate != nil {
		t.Fatal("没有可判断的成员，晋级率须为空", n, total, rate)
	}
	if r.Result.Records[0].Value.Upper.Streak.Exact || r.Stats[1].Yesterday.Denominator != 0 || r.Stats[1].Yesterday.Mean != nil {
		t.Fatal(r.Stats)
	}
}

func TestAdvancementWithoutComparableReturn(t *testing.T) {
	id := limitID(model.VenueXSHG, "AA")
	q := limitQuery(id, "2026-07-06", calendar.Open, calendar.Open)
	first := limitRow(id, q.Dates.Start, "10", "11")
	next := limitRow(id, q.Dates.End, "11", "12.10")
	next.Base = nil
	reported := stock.QuoteInput{ID: id, Date: next.Date, Basis: stock.Unadjusted, Fields: stock.QuoteFields[model.Value]{
		Last: next.FinalClose, UpperLimit: limitValue("12.10", model.CurrencyCNY), LowerLimit: limitValue("9.90", model.CurrencyCNY),
	}}
	next.Quote = reportedLimitQuote(t, reported, time.Date(2026, 7, 7, 7, 0, 0, 0, time.UTC))
	q.Inputs = []signal.LimitInput{first, next}
	pool := limitMust(signal.AnalyzeLimits(context.Background(), q)).Stats[1].Yesterday
	n, total, rate := pool.Advancement()
	if n != 1 || total != 1 || rate == nil || rate.Cmp(big.NewRat(1, 1)) != 0 || pool.Denominator != 0 || pool.Mean != nil {
		t.Fatal("原始限价可以证明晋级，不能补造今日参考价", n, total, rate, pool)
	}
}

func TestLimitCalendarGap(t *testing.T) {
	id := limitID(model.VenueXSHE, "AA")
	q := limitQuery(id, "2026-07-06", calendar.Open, calendar.Open, calendar.Open)
	pub := model.Publication{Day: "2026-01-01", Zone: "Asia/Shanghai"}
	q.Calendar = limitMust(calendar.New(q.Calendar.Info(), []calendar.Day{
		{Date: q.Dates.Start, Status: calendar.Open, Version: "v1", Published: pub},
		{Date: q.Dates.End, Status: calendar.Open, Version: "v1", Published: pub},
	}))
	q.Inputs = []signal.LimitInput{limitRow(id, q.Dates.Start, "10", "11"), limitRow(id, q.Dates.End, "11", "12.10")}
	got, err := signal.AnalyzeLimits(context.Background(), q)
	if !errors.Is(err, calendar.ErrGap) || len(got.Stats) != 0 {
		t.Fatal("日历断档时不能把两日视为相邻交易日", got, err)
	}
}

func TestLimitBeijingRounding(t *testing.T) {
	id := limitID(model.VenueBJSE, "AA")
	q := limitQuery(id, "2026-07-06", calendar.Open)
	in := limitRow(id, q.Dates.Start, "10.01", "13.01")
	in.Profile.Board = signal.LimitBeijing
	q.Inputs = []signal.LimitInput{in}
	partial, err := signal.AnalyzeLimits(context.Background(), q)
	if !errors.Is(err, model.ErrInexact) || !errors.Is(err, signal.ErrLimitPrice) || partial.Stats[0].Unknown != 1 {
		t.Fatal(err)
	}
	// 合成场所另有正式舍入约定，由使用者明示后才能推导。
	for i, r := range q.Rules {
		if r.Venue == id.Venue && r.Profile == in.Profile && r.Dates.Contains(in.Date) {
			q.Rules[i].Rounding = model.RoundHalfAway
			q.Rules[i].Evidence = in.Evidence
		}
	}
	got := limitMust(signal.AnalyzeLimits(context.Background(), q))
	if got.Stats[0].UpperCloses != 1 {
		t.Fatal(got.Stats)
	}
}
