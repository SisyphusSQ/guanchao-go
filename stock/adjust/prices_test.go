package adjust_test

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/adjust"
)

var (
	id     = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000007"}
	dates  = model.DateRange{Start: "2024-07-01", End: "2024-07-05"}
	cutoff = time.Date(2024, 7, 6, 1, 0, 0, 0, time.UTC)
	mid    = model.Date("2024-07-03")
)

func value(t *testing.T, s string, u model.Unit) model.Value {
	t.Helper()
	var c model.Currency
	if u == model.UnitCurrency || u == model.UnitCent {
		c = model.CurrencyCNY
	}
	v, err := model.ParseValue(s, u, c)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func quotes(t *testing.T, skip ...model.Date) stock.DailyResult {
	t.Helper()
	var rows []stock.DailyInput
	var days []model.Date
	for i, c := range []string{"120", "100", "60", "63", "45"} {
		d, err := dates.Start.AddDays(i)
		if err != nil {
			t.Fatal(err)
		}
		omit := false
		for _, day := range skip {
			if d == day {
				omit = true
			}
		}
		if omit {
			continue
		}
		p := value(t, c, model.UnitCurrency)
		v := stock.DailyInput{ID: id, Date: d, Basis: stock.Unadjusted, Status: stock.Final, Open: p, High: p, Low: p, Close: p,
			Volume: value(t, "500", model.UnitShare), Amount: value(t, "23456.70", model.UnitCurrency)}
		if i == 1 {
			v.Open = value(t, "9900", model.UnitCent)
			v.High = value(t, "105", model.UnitCurrency)
			v.Low = value(t, "96", model.UnitCurrency)
		}
		rows = append(rows, v)
		days = append(days, d)
	}
	client := guanchao.NewClient()
	source, err := stock.NewDailySource("own-quotes", stock.DailySeries{ID: id, Dates: dates, Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Register(client); err != nil {
		t.Fatal(err)
	}
	r, err := stock.QueryDaily(context.Background(), client, guanchao.Selection{Source: "own-quotes", Method: model.MethodCustom}, stock.DailyRequest{ID: id, Dates: dates, Expected: days, Order: stock.Descending})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func day(d model.Date) model.Publication { return model.Publication{Day: d, Zone: "Asia/Shanghai"} }

func query(direction adjust.Direction) adjust.Query {
	return adjust.Query{ID: id, Dates: dates, AsOf: cutoff, Direction: direction, Scale: 4, Rounding: model.RoundHalfEven}
}

func action(t *testing.T, k equity.Kind, n string, base int64, d model.Date) equity.Action {
	t.Helper()
	u := model.UnitShare
	if k == equity.CashDividend {
		u = model.UnitCurrency
	}
	b := model.DecimalFromInt(base)
	a := equity.Action{Kind: k, Base: &b, Amount: value(t, n, u), Dates: equity.Dates{Ex: d}}
	if k == equity.CashDividend {
		a.Tax = equity.Gross
	}
	return a
}

func plan(name string, actions ...equity.Action) equity.Plan {
	return equity.Plan{Disclosure: equity.Disclosure{ID: id, PlanID: name, Version: "first", Reference: name, Published: day("2024-06-25")}, Stage: equity.Implemented, Actions: actions}
}

func book(t *testing.T, plans ...equity.Plan) *equity.Book {
	t.Helper()
	b, err := equity.NewBook("own-actions", plans)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func input(t *testing.T) adjust.Input {
	t.Helper()
	rights := action(t, equity.RightsIssue, "3", 10, mid)
	price, issued := value(t, "10", model.UnitCurrency), value(t, "250", model.UnitShare)
	rights.Price, rights.Issued = &price, &issued
	cash := action(t, equity.CashDividend, "20", 10, mid)
	bonus := action(t, equity.BonusShares, "2", 10, mid)
	capital := action(t, equity.Capitalization, "3", 10, mid)
	split := action(t, equity.Split, "3", 2, dates.End)
	combo := plan("distribution", cash, bonus, capital, bonus)
	b := book(t, plan("subscription", rights), combo, plan("split", split), combo)
	base := &adjust.RightsBasis{Reference: "rights-base", Shares: value(t, "0.10", model.UnitTenThousandShares), Published: day("2024-07-02")}
	return adjust.Input{Actions: b, ExDates: []adjust.ExDate{{Date: dates.End, Previous: "2024-07-04"}, {Date: mid, Previous: "2024-07-02", Rights: base}}}
}

func TestCombinedAndSplit(t *testing.T) {
	ctx := context.Background()
	daily, in := quotes(t), input(t)
	// 实际配股比例 250/1000。第一步参考价 (100−2+10/4)/(1+1/2+1/4)=402/7。
	// 拆股参考价 63/(3/2)=42。两步累计倍率 (350/201)*(3/2)=175/67。
	for _, tc := range []struct {
		direction    adjust.Direction
		base, anchor model.Date
		want         []string
	}{
		{adjust.Forward, "", dates.End, []string{"45.9429", "38.2857", "40.0000", "42.0000", "45"}},
		{adjust.Backward, "", dates.Start, []string{"120", "100", "104.4776", "109.7015", "117.5373"}},
		{adjust.Forward, "2024-07-04", "2024-07-04", []string{"68.9143", "57.4286", "60", "63", "67.5000"}},
	} {
		q := query(tc.direction)
		q.Base = tc.base
		out, err := adjust.Prices(ctx, daily, q, in)
		if err != nil || out.Anchor != tc.anchor || len(out.Result.Records) != 5 || len(out.Steps) != 2 {
			t.Fatalf("复权 %v %v", out, err)
		}
		if out.Steps[0].ReferencePrice.Cmp(big.NewRat(402, 7)) != 0 || out.Steps[1].Multiplier.Cmp(big.NewRat(3, 2)) != 0 ||
			len(out.Steps[0].Events) != 4 || out.ActionSource.Source != "own-actions" {
			t.Fatal(out.Steps)
		}
		for i, want := range tc.want {
			p := out.Result.Records[i].Value
			if p.Adjusted.Close.String() != want || p.Raw.Amount.Normalized.Number.String() != "23456.70" || p.Raw.Volume.Normalized.Number.String() != "500" {
				t.Fatalf("%s %s %s 要 %s", tc.direction, p.Raw.Date, p.Adjusted.Close, want)
			}
		}
		if _, err := json.Marshal(out); err != nil {
			t.Fatal(err)
		}
		if tc.anchor == dates.End {
			p := out.Result.Records[1].Value
			if p.Ratio.Cmp(big.NewRat(67, 175)) != 0 || p.Adjusted.Open.String() != "37.9029" || p.Adjusted.High.String() != "40.2000" || p.Adjusted.Low.String() != "36.7543" {
				t.Fatal("开高低倍率", p.Adjusted)
			}
			*p.Raw.Close.Source.Number = model.DecimalFromInt(0)
			p.Ratio.SetInt64(0)
			*out.Steps[0].Rights.Shares.Number = model.DecimalFromInt(0)
		}
	}
	q := query(adjust.Original)
	q.Scale, q.Base = -1, "invalid"
	in.ExDates = nil
	raw, err := adjust.Prices(ctx, daily, q, in)
	if err != nil || raw.Result.Records[1].Value.Raw.Close.Source.Number.String() != "100" || raw.Result.Records[1].Value.Adjusted != nil ||
		daily.Result.Records[0].Value.Date != dates.End {
		t.Fatal("原价受复权计算影响", err)
	}
}

func TestNoActionsAndAnchor(t *testing.T) {
	ctx := context.Background()
	q := query(adjust.Forward)
	daily := quotes(t, mid)
	q.Suspended = []model.Date{mid}
	in := adjust.Input{ExDates: []adjust.ExDate{}}
	one, err := adjust.Prices(ctx, daily, q, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range one.Result.Records {
		if !reflect.DeepEqual(*row.Value.Raw.Close.Normalized.Number, row.Value.Adjusted.Close) {
			t.Fatal("无事区间价格改变")
		}
	}
	q.Base = mid
	before, err := adjust.Prices(ctx, daily, q, in)
	if !errors.Is(err, adjust.ErrAnchor) || len(before.Result.Failures) != 1 || *before.Result.Failures[0].Coverage.Dates != dates || before.Result.Records[0].Value.Adjusted != nil {
		t.Fatal("停牌锚点被替换", before, err)
	}
	q.Base = "2024-07-02"
	if _, err := adjust.Prices(ctx, daily, q, adjust.Input{}); !errors.Is(err, adjust.ErrMissingFactor) {
		t.Fatal("无依据不能认定无事件", err)
	}
}

func TestUnpublishedTermsAndCancellation(t *testing.T) {
	ctx := context.Background()
	daily := quotes(t)
	cash := plan("cash", action(t, equity.CashDividend, "1", 1, mid))
	bonus := plan("bonus", action(t, equity.BonusShares, "1", 10, mid))
	bonus.Published = day("2024-07-08")
	q := query(adjust.Forward)
	in := adjust.Input{Actions: book(t, cash), ExDates: []adjust.ExDate{{Date: mid, Previous: "2024-07-02", Expected: []equity.Kind{equity.CashDividend, equity.BonusShares}}}}
	early, err := adjust.Prices(ctx, daily, q, in)
	if !errors.Is(err, adjust.ErrMissingFactor) || !errors.Is(err, model.ErrPartial) || len(early.Result.Failures) != 1 ||
		*early.Result.Failures[0].Coverage.Dates != (model.DateRange{Start: dates.Start, End: "2024-07-02"}) {
		t.Fatal("缺同日项目", early, err)
	}
	for i, row := range early.Result.Records {
		if (row.Value.Adjusted == nil) != (i < 2) {
			t.Fatal("缺口错误", row)
		}
	}
	in.Actions = book(t, cash, bonus)
	again, err := adjust.Prices(ctx, daily, q, in)
	if !errors.Is(err, adjust.ErrMissingFactor) || !reflect.DeepEqual(early, again) {
		t.Fatal("未来补充公告改写历史", err)
	}
	q.AsOf = cutoff.AddDate(0, 0, 3)
	known, err := adjust.Prices(ctx, daily, q, in)
	if err != nil || known.Steps[0].ReferencePrice.Cmp(big.NewRat(90, 1)) != 0 {
		t.Fatal(known, err)
	}
	cancelled := bonus
	cancelled.Stage, cancelled.Version, cancelled.Replaces, cancelled.Published = equity.Cancelled, "cancel", "first", day("2024-07-10")
	in.Actions = book(t, bonus, cancelled)
	in.ExDates = []adjust.ExDate{}
	q.AsOf = cutoff.AddDate(0, 0, 5)
	got, err := adjust.Prices(ctx, daily, q, in)
	if err != nil || len(got.Steps) > 0 || got.Result.Records[1].Value.Adjusted.Close.String() != "100" {
		t.Fatal("取消方案参与计算", got, err)
	}
	in = input(t)
	in.ExDates[1].Rights.Published = day("2024-08-01")
	out, err := adjust.Prices(ctx, daily, q, in)
	if !errors.Is(err, adjust.ErrMissingFactor) || out.Steps[0].Rights != nil || out.Result.Records[2].Value.Adjusted.Close.String() != "40.0000" {
		t.Fatal("未来配股基数或跨缺口计算", err)
	}
}

func TestPreviousCloseAndPartialWindow(t *testing.T) {
	ctx := context.Background()
	q := query(adjust.Backward)
	withoutClose := quotes(t, "2024-07-02")
	in := input(t)
	r, err := adjust.Prices(ctx, withoutClose, q, in)
	affected := model.DateRange{Start: mid, End: dates.End}
	if !errors.Is(err, adjust.ErrQuote) || *r.Result.Failures[0].Coverage.Dates != affected || r.Result.Records[1].Value.Adjusted != nil {
		t.Fatal("以后前收补缺", err)
	}
	// 明确确认跨停牌的前收日，不能自行找上一行。
	in.ExDates[1].Previous = dates.Start
	if _, err := adjust.Prices(ctx, withoutClose, q, in); err != nil {
		t.Fatal(err)
	}
	q.Base = "2024-07-04"
	in.ExDates = []adjust.ExDate{{Date: mid, Previous: dates.Start}, {Date: dates.End, Previous: mid}}
	r, err = adjust.Prices(ctx, withoutClose, q, in)
	if !errors.Is(err, adjust.ErrMissingFactor) || !errors.Is(err, adjust.ErrQuote) || len(r.Result.Failures) != 2 || r.Result.Records[2].Value.Adjusted == nil || r.Result.Records[3].Value.Adjusted != nil {
		t.Fatal("锚点两侧缺失因子范围", r, err)
	}
}

func TestQuotePublicationAndRawSafety(t *testing.T) {
	ctx := context.Background()
	q := query(adjust.Forward)
	q.AsOf = cutoff.Add(-16 * time.Hour)
	q.Base = dates.End
	daily := quotes(t)
	in := input(t)
	if r, err := adjust.Prices(ctx, daily, q, in); !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, adjust.ErrAnchor) || len(r.Result.Records) != 4 {
		t.Fatal("盘中读取当日只有日期的收盘价", r, err)
	}
	stamp, err := model.ParseInstant("2024-07-05T16:30:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	q.QuoteTimes = map[model.Date]model.Publication{dates.End: {At: &stamp}}
	q.AsOf = stamp.Time()
	if _, err := adjust.Prices(ctx, daily, q, in); err != nil {
		t.Fatal(err)
	}
	q.Suspended = []model.Date{dates.End}
	if r, err := adjust.Prices(ctx, daily, q, in); !errors.Is(err, adjust.ErrAnchor) || !errors.Is(err, adjust.ErrQuote) || len(r.Result.Records) != 4 {
		t.Fatal(err)
	}
	q.Suspended = nil
	q.Rounding = model.RoundExact
	if r, err := adjust.Prices(ctx, daily, q, in); !errors.Is(err, model.ErrInexact) || r.Result.Records[0].Value.Adjusted != nil || r.Result.Records[0].Value.Ratio == nil {
		t.Fatal("拒绝丢精度仍要给精确倍率", err)
	}
	daily.Result.Records[0].Value.Basis = stock.Adjusted
	if _, err := adjust.Prices(ctx, daily, q, in); !errors.Is(err, stock.ErrPriceBasis) {
		t.Fatal("二次复权", err)
	}
}

func sourceFactor(t *testing.T, date model.Date, ratio string) adjust.Factor {
	t.Helper()
	return adjust.Factor{ID: id, Date: date, Value: value(t, ratio, model.UnitRatio), Convention: adjust.Multiply, Definition: "gross-v1", Basis: "base-2024", Version: "initial", Reference: "own-period", Published: day(date)}
}

func factors(t *testing.T, rows ...adjust.Factor) *adjust.FactorBook {
	t.Helper()
	b, err := adjust.NewFactorBook("own-factors", rows)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSourceFactors(t *testing.T) {
	ctx := context.Background()
	daily := quotes(t)
	first := sourceFactor(t, dates.Start, "1.200")
	second := sourceFactor(t, "2024-07-02", "1.20")
	last := sourceFactor(t, dates.End, "2.4")
	ambiguous := sourceFactor(t, mid, "1.5")
	conflict := sourceFactor(t, mid, "2")
	mismatch := sourceFactor(t, "2024-07-04", "2.4")
	mismatch.Basis = "other"
	future := sourceFactor(t, dates.Start, "3")
	future.Version, future.Published = "correction", day("2024-07-08")
	b := factors(t, last, ambiguous, conflict, first, first, second, mismatch, future)
	client := guanchao.NewClient()
	if err := b.Register(client); err != nil {
		t.Fatal(err)
	}
	r, err := guanchao.Query(ctx, client, adjust.FactorEndpoint(), guanchao.Selection{Source: "own-factors", Method: model.MethodCustom}, adjust.FactorQuery{ID: id, Dates: dates, AsOf: cutoff})
	if !errors.Is(err, adjust.ErrFactorConflict) || len(r.Records) != 4 || r.Records[0].Value.Value.Number.String() != "1.200" {
		t.Fatal("原始版本和冲突", r, err)
	}
	*r.Records[0].Value.Value.Number = model.DecimalFromInt(0)
	q := query(adjust.Forward)
	out, err := adjust.Prices(ctx, daily, q, adjust.Input{Factors: b})
	if !errors.Is(err, adjust.ErrFactorConflict) || !errors.Is(err, adjust.ErrFactorBasis) || len(out.Result.Failures) != 2 || len(out.Steps) != 0 {
		t.Fatal("不等价基准或同日冲突", out, err)
	}
	prices := out.Result.Records
	if prices[0].Value.Adjusted.Close.String() != "60.0000" || prices[1].Value.Adjusted.Close.String() != "50.0000" ||
		prices[2].Value.Adjusted != nil || prices[3].Value.Adjusted != nil || prices[4].Value.Adjusted.Close.String() != "45" {
		t.Fatal(prices)
	}
	if _, err := json.Marshal(out); err != nil {
		t.Fatal(err)
	}
	q.AsOf = cutoff.AddDate(0, 0, 3)
	updated, err := adjust.Prices(ctx, daily, q, adjust.Input{Factors: b})
	if !errors.Is(err, adjust.ErrFactorBasis) || updated.Result.Records[0].Value.Adjusted.Close.String() != "150.0000" {
		t.Fatal("迟到修正", err)
	}
	q.Base = mid
	if out, err := adjust.Prices(ctx, daily, q, adjust.Input{Factors: b}); !errors.Is(err, adjust.ErrFactorConflict) || *out.Result.Failures[0].Coverage.Dates != dates || out.Result.Records[0].Value.Adjusted != nil {
		t.Fatal("基准冲突", err)
	}
	q.Base = ""
	in := input(t)
	in.Factors = b
	if _, err := adjust.Prices(ctx, daily, q, in); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("混用来源和本地", err)
	}
	q.Direction = adjust.Original
	if raw, err := adjust.Prices(ctx, daily, q, in); err != nil || raw.Factors != nil || len(raw.Steps) > 0 {
		t.Fatal("原价触发了复权", err)
	}
}

func TestSourceMissingDefinition(t *testing.T) {
	ctx := context.Background()
	daily := quotes(t)
	q := query(adjust.Backward)
	first := sourceFactor(t, dates.Start, "2")
	second := sourceFactor(t, "2024-07-02", "1")
	third := sourceFactor(t, mid, "1")
	first.Convention, second.Convention, third.Convention = adjust.Divide, adjust.Divide, adjust.Divide
	third.Definition = ""
	b := factors(t, first, second, third)
	r, err := adjust.Prices(ctx, daily, q, adjust.Input{Factors: b})
	if !errors.Is(err, adjust.ErrMissingFactor) || !errors.Is(err, adjust.ErrFactorBasis) || r.Result.Records[1].Value.Adjusted.Close.String() != "200.0000" || len(r.Factors.Records) != 3 {
		t.Fatal("倒数约定或缺定义", r, err)
	}
}

func TestMissingMiddleQuoteKeepsKnownEndpoints(t *testing.T) {
	daily := quotes(t, mid)
	daily.Result.Completeness = model.Partial
	gap := model.DateRange{Start: mid, End: mid}
	daily.Result.Failures = []model.Failure{{Instrument: &id, Object: "missing_day",
		Coverage: model.Coverage{Market: id.Market, Dates: &gap}, Err: model.NewError(model.ErrNotCovered, stock.ErrMissingDay)}}
	for _, d := range []adjust.Direction{adjust.Forward, adjust.Backward} {
		r, err := adjust.Prices(context.Background(), daily, query(d), adjust.Input{ExDates: []adjust.ExDate{}})
		if !errors.Is(err, stock.ErrMissingDay) || errors.Is(err, adjust.ErrAnchor) || r.Result.Records[0].Value.Adjusted == nil {
			t.Fatal("非端点缺口阻断已确认的首末报价", err)
		}
		r.Result.Failures[0].Coverage.Dates.End = dates.End
		if gap.End != mid {
			t.Fatal("失败区间回写至日线输入")
		}
	}
}

func TestQuoteTradingDayBoundary(t *testing.T) {
	stamp := func(s string) model.Publication {
		t.Helper()
		v, err := model.ParseInstant(s)
		if err != nil {
			t.Fatal(err)
		}
		return model.Publication{At: &v}
	}
	q := query(adjust.Forward)
	q.Base = dates.End
	daily := quotes(t)
	input := adjust.Input{ExDates: []adjust.ExDate{}}
	intraday := time.Date(2024, 7, 5, 2, 0, 0, 0, time.UTC)
	later := cutoff.AddDate(0, 0, 1)
	for _, tc := range []struct {
		name string
		at   time.Time
		pub  model.Publication
		want error
	}{
		{"盘中误挂昨日日期", intraday, day("2024-07-04"), model.ErrInvalidTime},
		{"上海日界之前一纳秒", intraday, stamp("2024-07-04T15:59:59.999999999Z"), model.ErrInvalidTime},
		{"东京同名日期横跨上海零点", later, model.Publication{Day: dates.End, Zone: "Asia/Tokyo"}, model.ErrTimeUncertain},
		{"上海当日整天结束", later, day(dates.End), nil},
		{"原文日期早一天但换算后已是当日", later, stamp("2024-07-04T23:30:00-10:00"), nil},
		{"次日更正仍未公开", cutoff, stamp("2024-07-06T10:00:00+08:00"), adjust.ErrQuote},
		{"次日更正已可见", later, stamp("2024-07-06T10:00:00+08:00"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q.AsOf = tc.at
			q.QuoteTimes = map[model.Date]model.Publication{dates.End: tc.pub}
			out, err := adjust.Prices(context.Background(), daily, q, input)
			if tc.want != nil {
				if !errors.Is(err, tc.want) || !errors.Is(err, adjust.ErrAnchor) || out.Anchor != "" || len(out.Result.Records) != 4 {
					t.Fatalf("不可用报价入选 %s %v", out.Anchor, err)
				}
				return
			}
			if err != nil || out.Anchor != dates.End || len(out.Result.Records) != 5 || !reflect.DeepEqual(out.Result.Records[4].Value.Published, tc.pub) {
				t.Fatalf("合法报价未入选 %s %v", out.Anchor, err)
			}
		})
	}
}

func TestOwnFactorEnvironment(t *testing.T) {
	b := factors(t, sourceFactor(t, dates.Start, "1.200"))
	sel := guanchao.Selection{Source: "own-factors", Method: model.MethodCustom}
	q := adjust.FactorQuery{ID: id, Dates: model.DateRange{Start: dates.Start, End: dates.Start}, AsOf: cutoff}
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := b.RegisterFor(c, env); err != nil {
		t.Fatal(err)
	}
	r, err := guanchao.Query(t.Context(), c, adjust.FactorEndpoint(), sel, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Value.Number.String() != "1.200" {
		t.Fatal(r, err)
	}
	local := guanchao.NewClient()
	if err := b.RegisterFor(local, env); err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(local, adjust.FactorEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}
