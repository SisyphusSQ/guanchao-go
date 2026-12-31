package derivative_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const metalHeader = "合约代码,场次时刻,状态,币种,报价重量,开盘价,最高价,最低价,收盘价,结算价,成交量,成交单位,成交额(元)\n"

func metalNumber(t *testing.T, raw string) model.Decimal {
	t.Helper()
	v, err := model.ParseDecimal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// 规格参照上金所公开合约参数。价格、成交、场次及发布时间均为自制测试值。
func metalData(t *testing.T) derivative.Data {
	t.Helper()
	var data derivative.Data
	for _, tc := range []struct {
		code, alias, product string
		metal                derivative.Metal
		trade                derivative.MetalTrade
		purity, unit         string
		perLot               int64
		lotUnit              string
		bar                  int64
		settlement           string
	}{
		{"Au99.99", "Au9999", "Au", derivative.Gold, derivative.PhysicalSpot, "99.99", "元/克", 10, "克/手", 1, "实物 T+0"},
		{"Au(T+D)", "Au（T+D）", "Au", derivative.Gold, derivative.DeferredDelivery, "99.95", "元/克", 1, "千克/手", 3, "交收申报配对当日"},
		{"Ag99.99", "Ag9999", "Ag", derivative.Silver, derivative.PromptSpot, "99.99", "元/千克", 15, "千克/手", 15, "实物 T+2"},
		{"Ag(T+D)", "Ag（T+D）", "Ag", derivative.Silver, derivative.DeferredDelivery, "99.99", "元/千克", 1, "千克/手", 15, "交收申报配对当日"},
		{"Pt99.95", "Pt9995", "Pt", derivative.Platinum, derivative.PhysicalSpot, "99.95", "元/克", 1, "千克/手", 1, "实物 T+0"},
	} {
		k := derivative.Key{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueSGE, Asset: model.AssetMetal, Code: tc.code}, Product: tc.product, Kind: derivative.Spot}
		if tc.trade == derivative.DeferredDelivery {
			k.Kind = derivative.Deferred
		}
		c := derivative.Contract{Key: k, Aliases: []string{tc.alias}, Published: publication, Reference: "terms"}
		purity := metalNumber(t, tc.purity)
		metal := &derivative.MetalTerms{Metal: tc.metal, Trade: tc.trade, MinPurity: purity,
			Delivery: []derivative.MetalBarSpec{{Weight: model.DecimalFromInt(tc.bar), Unit: derivative.Kilogram, MinPurity: purity}}}
		if tc.code == "Au(T+D)" {
			metal.Delivery = append(metal.Delivery, derivative.MetalBarSpec{Weight: model.DecimalFromInt(1), Unit: derivative.Kilogram, MinPurity: metalNumber(t, "99.99"), Alternative: true})
		}
		r := terms(c)
		r.PriceUnit, r.MultiplierUnit, r.Multiplier = tc.unit, tc.lotUnit, model.DecimalFromInt(tc.perLot)
		r.Settlement, r.Metal, r.OpenInterest = tc.settlement, metal, ""
		r.Tick = metalNumber(t, "0.01")
		if tc.metal == derivative.Silver {
			r.Tick = model.DecimalFromInt(1)
		}
		data.Contracts = append(data.Contracts, c)
		data.Rules = append(data.Rules, r)
		if k.Kind == derivative.Spot {
			first := calendar.Session{Kind: calendar.Continuous, Period: span(t, "2024-06-14T09:00:00", "2024-06-14T15:30:00")}
			night := calendar.Session{Kind: derivative.Night, Period: span(t, "2024-06-14T20:00:00", "2024-06-15T02:30:00")}
			next := calendar.Session{Kind: calendar.Continuous, Period: span(t, "2024-06-17T09:00:00", "2024-06-17T15:30:00")}
			data.Schedules = append(data.Schedules, schedule(c, day("2024-06-14", calendar.Open, first),
				day("2024-06-15", calendar.Weekend), day("2024-06-16", calendar.Weekend), day("2024-06-17", calendar.Open, night, next)))
		}
	}
	return data
}

func metalFile(t *testing.T, session derivative.MetalSession, body string) derivative.MetalFile {
	t.Helper()
	at := instant(t, "2024-06-17T16:00:00+08:00")
	if session == derivative.MetalNight {
		at = instant(t, "2024-06-15T02:31:00+08:00")
	}
	return derivative.MetalFile{MetalReport: derivative.MetalReport{Date: "2024-06-17", Session: session, Published: model.Publication{At: &at},
		Version: "original", Reference: "synthetic", VolumeBasis: derivative.DoubleSided}, Reader: strings.NewReader(metalHeader + body), Options: table.Options{Format: table.CSV}}
}

func metalRequest(t *testing.T, code string, kind derivative.Kind) derivative.MetalQuery {
	t.Helper()
	return derivative.MetalQuery{Code: code, Kind: kind, Session: derivative.MetalDaily,
		Dates: model.DateRange{Start: "2024-06-17", End: "2024-06-17"}, AsOf: instant(t, "2024-06-18T12:00:00+08:00").Time()}
}

func readMetal(t *testing.T, data derivative.Data, files ...derivative.MetalFile) *derivative.Metals {
	t.Helper()
	b, err := derivative.ReadMetals(context.Background(), "own-metal", catalog(t, data), files...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const spotRow = "Au9999,,成交,CNY,克,508,511,506,510.00,,2,手,10200"
const deferredRow = "Au(T+D),,成交,CNY,克,505,512,504,511.00,510.50,2,手,1020000"

func TestMetalIdentityAndWeights(t *testing.T) {
	body := strings.Join([]string{spotRow, deferredRow,
		"Ag99.99,,成交,CNY,千克,8001,8005,7998,8004,,2,手,240060",
		"Ag（T+D）,,成交,CNY,千克,8001,8010,7998,8008,8004,2,手,16008",
		"Pt99.95,,成交,CNY,克,230,235,228,231,,1.5,千克,345000"}, "\n")
	data := metalData(t)
	files := metalFile(t, derivative.MetalDaily, body)
	b := readMetal(t, data, files)
	// 变更原始输入，不得改变查询结果。
	data.Rules[1].Metal.Delivery[0].Weight = model.DecimalFromInt(99)
	data.Rules[1].Metal.Trade = derivative.PromptSpot
	client := guanchao.NewClient()
	if err := b.RegisterHistory(client); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sel := guanchao.Selection{Source: "own-metal", Method: model.MethodFile}
	var bars []derivative.MetalBar
	for _, tc := range []struct {
		code                 string
		kind                 derivative.Kind
		price, grams, amount string
	}{
		{"Au99.99", derivative.Spot, "510.00", "20", "10200"},
		{"Au（T+D）", derivative.Deferred, "511.00", "2000", "1020000"},
		{"Ag9999", derivative.Spot, "8.004", "30000", "240060"},
		{"Ag(T+D)", derivative.Deferred, "8.008", "2000", "16008"},
		{"Pt9995", derivative.Spot, "231", "1500", "345000"},
	} {
		q := metalRequest(t, tc.code, tc.kind)
		r, err := guanchao.Query(ctx, client, derivative.MetalHistoryEndpoint(), sel, q)
		if err != nil || len(r.Records) != 1 || r.Meta.Method != model.MethodFile {
			t.Fatal(tc, r, err)
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
		v := r.Records[0].Value
		if v.Spec.Kind != tc.kind || v.Quote.PerGram.Close.String() != tc.price || v.Quote.Grams.Cmp(metalNumber(t, tc.grams)) != 0 ||
			v.Quote.Amount.String() != tc.amount || v.Quote.VolumeBasis != derivative.DoubleSided {
			t.Fatal(tc, v.Quote)
		}
		bars = append(bars, v)
	}
	if bars[0].Quote.RawCode != "Au9999" || bars[0].Quote.Prices.Settlement != nil ||
		bars[1].Quote.Prices.Settlement.String() != "510.50" || bars[1].Spec.Rule.Metal.Trade != derivative.DeferredDelivery ||
		bars[1].Spec.Rule.Metal.Delivery[0].Weight.String() != "3" || !bars[1].Spec.Rule.Metal.Delivery[1].Alternative {
		t.Fatal(bars[:2])
	}
	for _, pair := range [][2]int{{0, 1}, {2, 3}, {0, 4}} {
		if _, err := bars[pair[0]].CloseDifference(bars[pair[1]]); !errors.Is(err, derivative.ErrMetalBasis) {
			t.Fatal(err)
		}
	}
	*bars[0].Quote.PerGram.Close = model.DecimalFromInt(1)
	if bars[0].Quote.Prices.Close.String() != "510.00" {
		t.Fatal("归一化值改变了原价")
	}
	bars[1].Spec.Rule.Metal.Delivery[0].Weight = model.DecimalFromInt(2)
	r, err := b.History(ctx, metalRequest(t, "Au(T+D)", derivative.Deferred))
	if err != nil || r.Records[0].Value.Spec.Rule.Metal.Delivery[0].Weight.String() != "3" {
		t.Fatal("交割锭切片别名", err)
	}
}

func TestMetalTimeAndRevisions(t *testing.T) {
	ctx := context.Background()
	first := metalFile(t, derivative.MetalNight, strings.Replace(spotRow, ",,", ",2024-06-14T16:16:00.000Z,", 1))
	next := metalFile(t, derivative.MetalNight, "Au99.99,2024-06-15T00:16:00+08:00,成交,CNY,克,508,515,506,514,,2,手,10240")
	at := instant(t, "2024-06-17T11:00:00+08:00")
	next.Published, next.Version = model.Publication{At: &at}, "revised"
	dayFile := metalFile(t, derivative.MetalDay, strings.Replace(spotRow, ",,", ",2024-06-17T10:01:00+08:00,", 1))
	b := readMetal(t, metalData(t), next, first, dayFile)
	q := metalRequest(t, "Au99.99", derivative.Spot)
	q.Session, q.AsOf = derivative.MetalNight, first.Published.At.Time()
	early, err := b.History(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	night := early.Records[0].Value
	local, err := night.Quote.Time.LocalDate()
	if err != nil || local != "2024-06-15" || night.Quote.Time.TradingDay != "2024-06-17" || night.Quote.Prices.Close.String() != "510.00" ||
		night.Quote.Time.At.String() != "2024-06-14T16:16:00.000Z" || night.Quote.Period.Kind != derivative.Night {
		t.Fatal(night.Quote, err)
	}
	q.AsOf = at.Time()
	late, err := b.History(ctx, q)
	if err != nil || late.Records[0].Value.Quote.Version != "revised" {
		t.Fatal(late, err)
	}
	diff, err := late.Records[0].Value.CloseDifference(night)
	if err != nil || diff.Cmp(model.DecimalFromInt(4)) != 0 {
		t.Fatal(diff, err)
	}
	q.AsOf, q.Session = dayFile.Published.At.Time(), derivative.MetalDay
	day, err := b.History(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := day.Records[0].Value.CloseDifference(night); !errors.Is(err, derivative.ErrMetalBasis) {
		t.Fatal(err)
	}
	q.Session = derivative.MetalDaily
	if _, err := b.History(ctx, q); !errors.Is(err, derivative.ErrMetalQuote) {
		t.Fatal("不拼接两场冒充日表", err)
	}
}

func TestMetalStates(t *testing.T) {
	ctx := context.Background()
	empty := metalFile(t, derivative.MetalDaily, "Au99.99,,无成交,CNY,克,,,,,,0,手,0")
	empty.Date = "2024-06-14"
	partial := metalFile(t, derivative.MetalDaily, "Au99.99,,成交,CNY,克,510,520,505,--,514,2,手,10120")
	q := metalRequest(t, "Au99.99", derivative.Spot)
	q.Dates.Start = empty.Date
	b := readMetal(t, metalData(t), empty, partial)
	got, err := b.History(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrMetalQuote) || len(got.Records) != 4 || len(got.Failures) != 1 ||
		got.Failures[0].Coverage.Dates.Start != "2024-06-17" {
		t.Fatal(got, err)
	}
	first, closed, missing := got.Records[0].Value, got.Records[1], got.Records[3].Value
	if first.State != derivative.MetalNoTrades || first.Quote.Grams.Sign() != 0 || first.Quote.Prices.Close != nil ||
		closed.Value.State != derivative.MetalClosed || closed.Value.Quote != nil || closed.Meta.Origin != model.OriginDerived ||
		missing.State != derivative.MetalTraded || missing.Quote.Prices.Close != nil || missing.Quote.Prices.Settlement.String() != "514" {
		t.Fatal(got)
	}
	if _, err := missing.CloseDifference(first); !errors.Is(err, derivative.ErrMetalQuote) {
		t.Fatal(err)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code string
		kind derivative.Kind
		want error
	}{
		{"Au99.95", derivative.Spot, model.ErrCodeNotFound},
		{"Au99.99", derivative.Deferred, model.ErrCodeNotFound},
		{"mAu(T+D)", derivative.Deferred, model.ErrCodeNotFound},
		{"Ag99.99", derivative.Spot, derivative.ErrMetalQuote},
	} {
		r, err := b.History(ctx, metalRequest(t, tc.code, tc.kind))
		if !errors.Is(err, tc.want) || len(r.Records) > 0 {
			t.Fatal("不能按相似标识替补", tc, r, err)
		}
	}
}

func TestMetalInvalidEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"weight", strings.Replace(spotRow, "克", "盎司", 1), derivative.ErrMetalWeight},
		{"quantity", strings.Replace(spotRow, "手", "份", 1), derivative.ErrMetalWeight},
		{"quote-basis", strings.Replace(spotRow, "克", "千克", 1), model.ErrUnitMismatch},
		{"currency", strings.Replace(spotRow, "CNY", "USD", 1), model.ErrUnitMismatch},
		{"lot", strings.Replace(spotRow, ",2,手", ",0.5,手", 1), model.ErrInvalidValue},
		{"false-absence", strings.Replace(spotRow, "成交", "无成交", 1), model.ErrInvalidValue},
		{"duplicate", spotRow + "\n" + strings.Replace(spotRow, "510.00", "509", 1), model.ErrVersionConflict},
		{"bad-price", strings.Replace(spotRow, "510.00", "invalid", 1), model.ErrParse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := readMetal(t, metalData(t), metalFile(t, derivative.MetalDaily, tc.body+"\n"+deferredRow))
			ctx := context.Background()
			r, err := b.History(ctx, metalRequest(t, "Au99.99", derivative.Spot))
			var detail *derivative.MetalError
			if !errors.Is(err, tc.want) || !errors.As(err, &detail) || detail.Row < 2 || len(r.Records) != 0 {
				t.Fatal(r, err, detail)
			}
			if (tc.want == derivative.ErrMetalWeight || tc.want == model.ErrParse) && detail.Column < 1 {
				t.Fatal("重量和数值解析错误应指明原列", detail)
			}
			if _, err := b.History(ctx, metalRequest(t, "Au(T+D)", derivative.Deferred)); err != nil {
				t.Fatal("不得污染同表其他合约", err)
			}
		})
	}
}

func TestMetalSessionLimits(t *testing.T) {
	for _, tc := range []struct {
		stamp string
		want  error
	}{
		{"", model.ErrTimeUncertain},
		{"2024-06-17T09:05:00+08:00", calendar.ErrConflict},
		{"2024-06-14T10:05:00+08:00", calendar.ErrConflict},
		{"2024-06-15T02:30:00+08:00", calendar.ErrOutsideSession},
	} {
		raw := strings.Replace(spotRow, ",,", ","+tc.stamp+",", 1)
		b := readMetal(t, metalData(t), metalFile(t, derivative.MetalNight, raw))
		q := metalRequest(t, "Au9999", derivative.Spot)
		q.Session = derivative.MetalNight
		if _, err := b.History(context.Background(), q); !errors.Is(err, tc.want) {
			t.Fatal(tc, err)
		}
	}
	f := metalFile(t, derivative.MetalDaily, spotRow)
	at := instant(t, "2024-06-17T09:01:00+08:00")
	f.Published = model.Publication{At: &at}
	b := readMetal(t, metalData(t), f)
	if _, err := b.History(context.Background(), metalRequest(t, "Au99.99", derivative.Spot)); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal("日行情不可在开市后一分钟定稿", err)
	}
}

func TestMetalCatalogLimits(t *testing.T) {
	data := metalData(t)
	future := fixture(model.VenueSHFE, "T2409", "2024-09")
	data.Contracts = append(data.Contracts, future)
	bad := terms(future)
	bad.Metal = data.Rules[0].Metal
	data.Rules = append(data.Rules, bad)
	if _, err := derivative.NewCatalog("invalid", data); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("期货不能混入贵金属现货专属规则", err)
	}
	data = metalData(t)
	data.Rules[1].Metal.Trade = derivative.PhysicalSpot
	if _, err := derivative.NewCatalog("invalid", data); !errors.Is(err, derivative.ErrMetalBasis) {
		t.Fatal(err)
	}
	data = metalData(t)
	data.Rules[0].Metal.Delivery[0].Unit = "件"
	if _, err := derivative.NewCatalog("invalid", data); !errors.Is(err, derivative.ErrMetalWeight) {
		t.Fatal(err)
	}
	c := catalog(t, metalData(t))
	for _, source := range []string{"s34", "s05"} {
		if _, err := derivative.ReadMetals(context.Background(), source, c, metalFile(t, derivative.MetalDaily, spotRow)); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal("禁止占用内置标识", source, err)
		}
	}
}

func TestMetalAliasNotStitched(t *testing.T) {
	data := metalData(t)
	first := data.Contracts[0]
	old := first
	old.ID.Code, old.LastTrading = "earlier", "2024-06-14"
	data.Contracts[0].Listed = "2024-06-15"
	data.Contracts = append(data.Contracts, old)
	oldRule := data.Rules[0]
	oldRule.Key = old.Key
	data.Rules = append(data.Rules, oldRule)
	before := metalFile(t, derivative.MetalDaily, spotRow)
	before.Date = "2024-06-14"
	after := metalFile(t, derivative.MetalDaily, spotRow)
	b := readMetal(t, data, before, after)
	q := metalRequest(t, "Au9999", derivative.Spot)
	q.Dates.Start = "2024-06-14"
	r, err := b.History(context.Background(), q)
	if !errors.Is(err, model.ErrAmbiguousCode) || len(r.Records) != 0 {
		t.Fatal("同一别名跨日换合约应拒绝拼接", r, err)
	}
}

// 上金所 2013-12-05 公告规定 2014-01-02 起 Au99.99 从 100 克/手改成 10 克/手。
// 日期和每手数取公告，成交手数、价格、金额、场次时刻均为合成值。
func TestMetalHistoricalLots(t *testing.T) {
	input := metalData(t)
	c, old := input.Contracts[0], input.Rules[0]
	dates := model.DateRange{Start: "2013-12-31", End: "2014-01-02"}
	known := model.Publication{Day: "2013-12-05", Zone: "Asia/Shanghai"}
	c.Published, old.Published = known, known
	old.Valid = model.DateRange{Start: dates.Start, End: "2014-01-01"}
	old.Multiplier = model.DecimalFromInt(100)
	now := old
	now.Valid = model.DateRange{Start: dates.End, End: dates.End}
	now.Multiplier, now.Version = model.DecimalFromInt(10), "changed"
	open := func(date model.Date) derivative.SessionDay {
		return day(date, calendar.Open, calendar.Session{Kind: calendar.Continuous, Period: span(t, string(date)+"T09:00:00", string(date)+"T15:30:00")})
	}
	s := schedule(c, open(dates.Start), day("2014-01-01", calendar.Holiday), open(dates.End))
	s.Dates = dates
	for i := range s.Days {
		s.Days[i].Published = model.Publication{Day: "2013-12-24", Zone: "Asia/Shanghai"}
	}
	data := derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{now, old}, Schedules: []derivative.Schedule{s}}
	file := func(date model.Date, price, amount string) derivative.MetalFile {
		f := metalFile(t, derivative.MetalDaily, strings.Join([]string{"Au99.99", "", "成交", "CNY", "克", price, price, price, price, "", "2", "手", amount}, ","))
		f.Date, f.Published = date, model.Publication{Day: date, Zone: "Asia/Shanghai"}
		return f
	}
	b := readMetal(t, data, file(dates.Start, "400", "80000"), file(dates.End, "402", "8040"))
	q := metalRequest(t, "Au9999", derivative.Spot)
	q.Dates, q.AsOf = dates, instant(t, "2014-01-03T09:00:00+08:00").Time()
	r, err := b.History(context.Background(), q)
	if err != nil || len(r.Records) != 3 {
		t.Fatal(r, err)
	}
	first, last := r.Records[0].Value, r.Records[2].Value
	if first.Quote.Grams.String() != "200" || last.Quote.Grams.String() != "20" || r.Records[1].Value.State != derivative.MetalClosed {
		t.Fatal(r)
	}
	change, err := last.CloseDifference(first)
	if err != nil || change.String() != "2" {
		t.Fatal(change, err)
	}
	last.Quote.PriceWeight = derivative.Kilogram
	if _, err := last.CloseDifference(first); !errors.Is(err, derivative.ErrMetalBasis) {
		t.Fatal("报价重量不同禁止直接相减", err)
	}
}
