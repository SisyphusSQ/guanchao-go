package index_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func instant(s string) model.Instant {
	at, err := model.ParseInstant(s)
	if err != nil {
		panic(err)
	}
	return at
}
func evidence(version, at string) index.Evidence {
	p := instant(at)
	return index.Evidence{Version: version, Published: model.Publication{At: &p}, Collected: instant("2025-08-01T16:04:06+08:00")}
}
func point(s string) *model.Decimal {
	n, err := model.ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return &n
}
func number(s string, u model.Unit, c model.Currency) *model.Value {
	v, err := model.ParseValue(s, u, c)
	if err != nil {
		panic(err)
	}
	return &v
}

const first model.Date = "2025-06-06"
const second model.Date = "2025-06-09"

var asOf = instant("2025-06-10T09:00:00+08:00").Time()

func sample() index.Series {
	w := index.Window{Dates: model.DateRange{Start: first, End: second}}
	meta := evidence("day-01", "2025-06-06T16:00:00+08:00")
	return index.Series{
		Info: index.Info{
			Key:  index.Key{Market: "CN", Compiler: "example-a", Code: "H00077", Version: "method-a", Kind: index.TotalReturn, Currency: "CNY"},
			Name: "甲示例全收益", Scope: "沪深样本，收盘后发布", Effective: w.Dates,
			Aliases:  []model.InstrumentID{{Market: "CN", Venue: "XSHG", Asset: model.AssetIndex, Code: "000077"}},
			Evidence: evidence("list-1", "2025-05-01T01:00:00Z"),
		},
		Daily: &index.Quotes{Window: w, Statistics: "成分股单边成交", Rows: []index.Bar{{
			Day: first, Evidence: meta, Open: point("1201.2"), High: point("1211.50"), Low: point("1198"), Close: point("1200.50"),
			Volume: number("150", model.UnitLot, ""), Amount: number("30.05", model.UnitTenThousand, "CNY"),
		}}},
		Valuations: []index.Estimates{
			{Basis: index.Basis{Method: "aggregate-v1", Capital: "total"}, Window: index.Window{Dates: model.DateRange{Start: first, End: first}, Snapshot: true},
				Rows: []index.Ratios{{Day: first, Evidence: meta, PETTM: point("14.20"), DividendYield: number("2.0%", model.UnitPercent, "")}}},
			{Basis: index.Basis{Method: "weighted-v1", Capital: "float"}, Window: w, Rows: []index.Ratios{{Day: first, Evidence: meta, PETTM: point("11"), PB: point("1.2")}}},
		},
	}
}
func decode(t *testing.T, s ...index.Series) (*index.Directory, error) {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return index.Read("own-index", bytes.NewReader(raw))
}
func read(t *testing.T, s ...index.Series) *index.Directory {
	t.Helper()
	d, err := decode(t, s...)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDirectory(t *testing.T) {
	ctx := context.Background()
	a, b, c, e, f := sample(), sample(), sample(), sample(), sample()
	b.Info.Key.Compiler = "example-b"
	c.Info.Key.Kind = index.Price
	e.Info.Key.Version = "method-b"
	f.Info.Key.Currency = "USD"
	d := read(t, a, b, c, e, f)
	q := index.Query{Market: "CN", Code: "H00077", Day: first, AsOf: asOf}
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatal(err)
	}
	q.Compiler = "example-a"
	r, err := d.Lookup(ctx, q)
	if err != nil || len(r.Records) != 4 {
		t.Fatal("不同版本、类型或币种被合并", err)
	}
	q.Kind, q.Version, q.Currency = index.TotalReturn, "method-a", "CNY"
	alias := a.Info.Aliases[0]
	q.Code, q.Alias = "", &alias
	i, err := d.Resolve(ctx, q)
	if err != nil || i.Key != a.Info.Key {
		t.Fatal(err)
	}
	i.Aliases[0].Code = "changed"
	if _, err := d.Resolve(ctx, q); err != nil {
		t.Fatal("结果修改影响了目录", err)
	}
	q.Alias.Asset = model.AssetStock
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("同码股票混入指数", err)
	}
	q.Alias = nil
	q.Code = "h00077"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("错误改写代码", err)
	}
}

func TestDailyAndCalendar(t *testing.T) {
	ctx := context.Background()
	s := sample()
	d := read(t, s)
	info := calendar.Info{Market: "CN", Venue: "XSHG", Source: "own-calendar", Zone: "Asia/Shanghai",
		Method: model.MethodFile, Origin: model.OriginRaw, Dates: s.Info.Effective}
	var days []calendar.Day
	for _, day := range []model.Date{first, "2025-06-07", "2025-06-08", second} {
		status := calendar.Open
		if day != first && day != second {
			status = calendar.Weekend
		}
		days = append(days, calendar.Day{Date: day, Status: status, Version: "one", Published: s.Info.Evidence.Published})
	}
	cal, err := calendar.New(info, days)
	if err != nil {
		t.Fatal(err)
	}
	q, err := index.FromCalendar(ctx, s.Info.Key, cal, info.Dates, asOf)
	if err != nil || len(q.Days) != 2 {
		t.Fatal(err)
	}
	r, err := d.Daily(ctx, q)
	if !errors.Is(err, index.ErrMissingDay) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Failures[0].Coverage.Dates.Start != second {
		t.Fatal("日线缺日定位", err)
	}
	b := r.Records[0]
	if b.Value.Close.String() != "1200.50" || b.Value.Volume.Unit != model.UnitLot || b.Value.Volume.Number.String() != "150" ||
		b.Value.Amount.Unit != model.UnitTenThousand || b.Value.Amount.Number.String() != "30.05" || b.Meta.Collected.String() != b.Value.Evidence.Collected.String() {
		t.Fatal("丢失原单位、数值或采集时间")
	}
	*b.Value.Amount.Number = model.Decimal{}
	q.Days = q.Days[:1]
	r, err = d.Daily(ctx, q)
	if err != nil || r.Records[0].Value.Amount.Number.Sign() == 0 {
		t.Fatal("修改了内部金额", err)
	}
	q.Key.Version = "other"
	if _, err := d.Daily(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("跨编制方法拼接", err)
	}
	cal, err = calendar.New(info, days[:3])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := index.FromCalendar(ctx, q.Key, cal, info.Dates, asOf); !errors.Is(err, calendar.ErrGap) {
		t.Fatal("忽略不完整日历", err)
	}
}

func TestValuations(t *testing.T) {
	ctx := context.Background()
	s := sample()
	d := read(t, s)
	q := index.ValuationRequest{Request: index.Request{Key: s.Info.Key, Days: []model.Date{first}, AsOf: asOf}, Basis: s.Valuations[0].Basis}
	r, err := d.Valuations(ctx, q)
	if !errors.Is(err, index.ErrMissingField) || r.Failures[0].Object != "index.valuation.pb" {
		t.Fatal(err)
	}
	v := r.Records[0].Value
	if v.PB != nil || v.PETTM.String() != "14.20" || v.DividendYield.Unit != model.UnitPercent || !v.Window.Snapshot {
		t.Fatal("跨口径补列或快照信息缺失")
	}
	q.Fields = []index.Indicator{index.PETTM}
	if _, err := d.Valuations(ctx, q); err != nil {
		t.Fatal(err)
	}
	q.Days = []model.Date{second}
	if _, err := d.Valuations(ctx, q); !errors.Is(err, index.ErrSnapshotOnly) {
		t.Fatal("快照冒充历史", err)
	}
	q.Days[0] = first
	q.Basis = s.Valuations[1].Basis
	r, err = d.Valuations(ctx, q)
	if err != nil || r.Records[0].Value.PETTM.String() != "11" {
		t.Fatal(err)
	}
	q.Basis.Capital = "total"
	if _, err := d.Valuations(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("跨股本合并", err)
	}
}

func TestAsOf(t *testing.T) {
	ctx := context.Background()
	s := sample()
	newer := s.Daily.Rows[0]
	newer.Close = point("1203.00")
	newer.Evidence = evidence("day-02", "2025-06-09T08:00:00Z")
	s.Daily.Rows = append([]index.Bar{newer}, s.Daily.Rows...)
	q := index.Request{Key: s.Info.Key, Days: []model.Date{first}, AsOf: asOf}
	d := read(t, s)
	for _, at := range []struct{ cutoff, want string }{
		{"2025-06-06T07:59:59Z", ""}, {"2025-06-09T07:59:59Z", "1200.50"}, {"2025-06-09T08:00:00Z", "1203.00"},
	} {
		q.AsOf = instant(at.cutoff).Time()
		r, err := d.Daily(ctx, q)
		if at.want == "" {
			if !errors.Is(err, index.ErrNotPublished) {
				t.Fatal(err)
			}
		} else if err != nil || r.Records[0].Value.Close.String() != at.want {
			t.Fatal(at.cutoff, err)
		}
	}
	s.Daily.Rows[0].Evidence.Published = model.Publication{Day: second, Zone: "Asia/Shanghai"}
	if _, err := read(t, s).Daily(ctx, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("擅定盘中发布时间", err)
	}
	s.Daily.Rows[0].Evidence.Published = s.Daily.Rows[1].Evidence.Published
	if _, err := read(t, s).Daily(ctx, q); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("任选冲突版本", err)
	}
}

func TestClient(t *testing.T) {
	ctx := context.Background()
	s := sample()
	d := read(t, s)
	c := guanchao.NewClient()
	for _, register := range []func(*guanchao.Client) error{d.RegisterDirectory, d.RegisterDaily, d.RegisterValuations} {
		if err := register(c); err != nil {
			t.Fatal(err)
		}
	}
	sel := guanchao.Selection{Source: "own-index", Method: model.MethodFile}
	dir, err := guanchao.Query(ctx, c, index.DirectoryEndpoint(), sel, index.Query{Market: "CN", Day: first, Code: s.Info.Key.Code, AsOf: asOf})
	if err != nil || len(dir.Records) != 1 || dir.Meta.Method != model.MethodFile {
		t.Fatal(err)
	}
	q := index.Request{Key: dir.Records[0].Value.Key, Days: []model.Date{first}, AsOf: asOf}
	bars, err := guanchao.Query(ctx, c, index.DailyEndpoint(), sel, q)
	if err != nil || bars.Meta.Origin != model.OriginRaw || bars.Records[0].Value.Key != s.Info.Key {
		t.Fatal(err)
	}
	valuations, err := guanchao.Query(ctx, c, index.ValuationEndpoint(), sel, index.ValuationRequest{Request: q, Basis: s.Valuations[0].Basis})
	if !errors.Is(err, index.ErrMissingField) || len(valuations.Records) != 1 {
		t.Fatal(err)
	}
}

func TestInvalidInput(t *testing.T) {
	for _, fn := range []func(s *index.Series){
		func(s *index.Series) { s.Info.Aliases[0].Asset = model.AssetStock },
		func(s *index.Series) { s.Info.Key.Version = "" },
		func(s *index.Series) { s.Daily.Rows[0].Low = point("1300") },
		func(s *index.Series) { s.Daily.Rows[0].Volume = number("99", model.UnitPercent, "") },
		func(s *index.Series) { s.Valuations[1].Window.Snapshot = true },
		func(s *index.Series) { s.Valuations[0].Basis = s.Valuations[1].Basis },
		func(s *index.Series) { s.Valuations[0].Rows[0].DividendYield = number("2", model.UnitCurrency, "CNY") },
	} {
		s := sample()
		fn(&s)
		if _, err := decode(t, s); !errors.Is(err, index.ErrInvalidSeries) {
			t.Fatal(err)
		}
	}
}

func TestZeroAndMissing(t *testing.T) {
	s := sample()
	b := &s.Daily.Rows[0]
	b.Volume = number("0", model.UnitShare, "")
	b.Amount = number("", model.UnitCurrency, "CNY")
	s.Daily.Rows = append(s.Daily.Rows, *b)
	s.Valuations[0].Basis.Capital = index.UnknownCapital
	d := read(t, s)
	ctx := context.Background()
	req := index.Request{Key: s.Info.Key, Days: []model.Date{first}, AsOf: asOf}
	r, err := d.Daily(ctx, req)
	if !errors.Is(err, index.ErrMissingField) || len(r.Failures) != 1 || r.Failures[0].Object != "index.daily.amount" ||
		len(r.Records) != 1 || r.Records[0].Value.Volume.Number.Sign() != 0 || r.Records[0].Value.Amount.Missing != model.MissingEmpty {
		t.Fatal("零与未报必须分开，完全相同的行只取一次", err)
	}
	v := index.ValuationRequest{Request: req, Basis: s.Valuations[0].Basis, Fields: []index.Indicator{index.PETTM}}
	if _, err := d.Valuations(ctx, v); err != nil {
		t.Fatal(err)
	}
	v.Days = append(v.Days, second)
	if _, err := d.Valuations(ctx, v); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("未知股本口径跨日合并", err)
	}
}

func TestDuplicateJSONMembers(t *testing.T) {
	raw, err := json.Marshal([]index.Series{sample()})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, field, replacement string }{
		{"同名收盘", `"Close":`, `"Close":"1201.00","Close":`},
		{"大小写碰撞", `"Close":`, `"close":"1201.00","Close":`},
		{"嵌套金额", `"Amount":{"number":`, `"Amount":{"number":"99.0","number":`},
		{"转义字段", `"Amount":{"number":`, `"Amount":{"Numb\u0065r":"99.0","number":`},
		{"披露时间", `"at":`, `"At":"2025-04-01T13:00:00Z","at":`},
		{"目录代码", `"Code":`, `"Code":"Other","code":`},
		{"重复对象", `"Daily":`, `"DAILY":{},"Daily":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := bytes.Replace(raw, []byte(tc.field), []byte(tc.replacement), 1)
			d, err := index.Read("own-index", bytes.NewReader(changed))
			if d != nil || !errors.Is(err, model.ErrParse) || !errors.Is(err, index.ErrDuplicateMember) {
				t.Fatal("不得覆盖已读字段", err)
			}
		})
	}
}

func TestRealizedDates(t *testing.T) {
	previousDay := model.Publication{Day: "2025-06-05", Zone: "Asia/Shanghai"}
	for _, change := range []func(s *index.Series){
		func(s *index.Series) { s.Daily.Rows[0].Evidence = evidence("d", "2025-06-05T15:59:59Z") },
		func(s *index.Series) { s.Daily.Rows[0].Evidence.Published = previousDay },
		func(s *index.Series) { s.Valuations[0].Rows[0].Evidence.Published = previousDay },
		func(s *index.Series) { s.Valuations[0].Rows[0].Evidence = evidence("v", "2025-06-06T01:59:59+10:00") },
		func(s *index.Series) { s.Daily.Rows[0].Evidence.Collected = instant("2025-06-05T23:59:59+08:00") },
	} {
		s := sample()
		change(&s)
		if _, err := decode(t, s); !errors.Is(err, index.ErrInvalidSeries) {
			t.Fatal("接受了业务日前已知的境内数据", err)
		}
	}
	s := sample()
	// 精确时刻在上海恰好是 6 日零时，目录允许提前发布。
	s.Daily.Rows[0].Evidence = evidence("midnight", "2025-06-05T16:00:00Z")
	s.Valuations[0].Rows[0].Evidence.Published = model.Publication{Day: first, Zone: "Asia/Shanghai"}
	d := read(t, s)
	req := index.Request{Key: s.Info.Key, Days: []model.Date{first}, AsOf: instant("2025-06-05T16:00:00Z").Time()}
	if _, err := d.Daily(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	// 6 日东京零点在上海仍是 5 日，其他市场不能借用上海规则。
	s.Info.Key.Market = "JP"
	s.Info.Aliases = nil
	s.Daily.Rows[0].Evidence = evidence("local", "2025-06-06T00:00:00+09:00")
	read(t, s)
}

func TestRepeatedCapture(t *testing.T) {
	ctx := context.Background()
	// 第一对是同一瞬间的两种原文。第三个时刻在绝对时间上更晚，日期文本却更小。
	a := instant("2025-06-07T00:01:00+08:00")
	b := instant("2025-06-06T16:01:00.00Z")
	c := instant("2025-06-06T09:02:00-07:00")
	for _, order := range [][]model.Instant{{a, b, c}, {c, b, a}} {
		s := sample()
		bar := s.Daily.Rows[0]
		ratio := s.Valuations[0].Rows[0]
		ratio.Evidence.Published = model.Publication{Day: first, Zone: "Asia/Shanghai"}
		s.Daily.Rows = nil
		s.Valuations[0].Rows = nil
		for _, capture := range order {
			bar.Evidence.Collected, ratio.Evidence.Collected = capture, capture
			s.Daily.Rows = append(s.Daily.Rows, bar)
			s.Valuations[0].Rows = append(s.Valuations[0].Rows, ratio)
		}
		d := read(t, s)
		q := index.Request{Key: s.Info.Key, Days: []model.Date{first}, AsOf: asOf}
		bars, err := d.Daily(ctx, q)
		if err != nil || len(bars.Records) != 1 {
			t.Fatal(err, bars)
		}
		row := bars.Records[0]
		if row.Value.Evidence.Collected.String() != b.String() || row.Meta.Collected.String() != b.String() || row.Value.Close.String() != "1200.50" {
			t.Fatal("日线采集时刻或原始精度丢失", row)
		}
		vq := index.ValuationRequest{Request: q, Basis: s.Valuations[0].Basis, Fields: []index.Indicator{index.PETTM}}
		values, err := d.Valuations(ctx, vq)
		if err != nil || len(values.Records) != 1 {
			t.Fatal(err, values)
		}
		v := values.Records[0]
		if v.Value.Evidence.Collected.String() != b.String() || v.Meta.Collected.String() != b.String() || v.Value.PETTM.String() != "14.20" {
			t.Fatal("估值采集时刻或原始精度丢失", v)
		}
		vq.AsOf = instant("2025-06-06T18:00:00+08:00").Time()
		if _, err := d.Valuations(ctx, vq); !errors.Is(err, model.ErrTimeUncertain) {
			t.Fatal("重复采集不能补足披露精度", err)
		}
	}
}

func TestRepeatedCaptureKeepsDistinctReleases(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		edit func(*index.Bar, *index.Ratios)
	}{
		{"precision", func(b *index.Bar, r *index.Ratios) { b.Close = point("1200.5"); r.PETTM = point("14.2") }},
		{"version", func(b *index.Bar, r *index.Ratios) { b.Evidence.Version = "other"; r.Evidence.Version = "other" }},
		{"fields", func(b *index.Bar, r *index.Ratios) {
			b.Volume = number("150", model.UnitShare, "")
			r.PB = point("1.1")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := sample()
			bar, ratio := s.Daily.Rows[0], s.Valuations[0].Rows[0]
			bar.Evidence.Collected = instant("2025-06-06T17:00:00+08:00")
			ratio.Evidence.Collected = bar.Evidence.Collected
			tc.edit(&bar, &ratio)
			s.Daily.Rows = append(s.Daily.Rows, bar)
			s.Valuations[0].Rows = append(s.Valuations[0].Rows, ratio)
			d := read(t, s)
			q := index.Request{Key: s.Info.Key, Days: []model.Date{first}, AsOf: asOf}
			if _, err := d.Daily(ctx, q); !errors.Is(err, model.ErrVersionConflict) {
				t.Fatal("合并了冲突日线", err)
			}
			if _, err := d.Valuations(ctx, index.ValuationRequest{Request: q, Basis: s.Valuations[0].Basis}); !errors.Is(err, model.ErrVersionConflict) {
				t.Fatal("合并了冲突估值", err)
			}
		})
	}
}

func TestIdenticalFiguresPublishedLater(t *testing.T) {
	s := sample()
	reissued := s.Valuations[0].Rows[0]
	at := instant("2025-06-09T16:00:00+08:00")
	reissued.Evidence.Published.At = &at
	reissued.Evidence.Collected = instant("2025-06-09T16:30:00+08:00")
	s.Valuations[0].Rows = append(s.Valuations[0].Rows, reissued)
	d := read(t, s)
	q := index.ValuationRequest{Request: index.Request{Key: s.Info.Key, Days: []model.Date{first}},
		Basis: s.Valuations[0].Basis, Fields: []index.Indicator{index.PETTM}}
	for _, expected := range s.Valuations[0].Rows {
		q.AsOf = expected.Evidence.Published.At.Time()
		r, err := d.Valuations(context.Background(), q)
		if err != nil || len(r.Records) != 1 || r.Records[0].Value.Evidence.Published.At.String() != expected.Evidence.Published.At.String() {
			t.Fatal("同值再次发布仍应按披露时间选版", err, r)
		}
	}
}

func TestPublishedPEKeepsItsBasis(t *testing.T) {
	s := sample()
	h := &s.Valuations[0]
	h.Basis = index.Basis{Method: "previous annual profit", Capital: index.UnknownCapital}
	h.Rows[0].PE = point("13.00")
	h.Rows[0].PETTM = nil
	d := read(t, s)
	q := index.ValuationRequest{Request: index.Request{Key: s.Info.Key, Days: []model.Date{first}, AsOf: asOf}, Basis: h.Basis, Fields: []index.Indicator{index.PE}}
	result, err := d.Valuations(t.Context(), q)
	if err != nil || len(result.Records) != 1 || result.Records[0].Value.PE.String() != "13.00" || result.Records[0].Value.PETTM != nil {
		t.Fatal(result, err)
	}
	*result.Records[0].Value.PE = *point("99")
	q.Fields = nil
	result, err = d.Valuations(t.Context(), q)
	if !errors.Is(err, index.ErrMissingField) || len(result.Failures) != 2 || result.Records[0].Value.PE.String() != "13.00" {
		t.Fatal(result, err)
	}
	q.Fields = []index.Indicator{index.PETTM}
	if _, err := d.Valuations(t.Context(), q); !errors.Is(err, index.ErrMissingField) {
		t.Fatal(err)
	}
	q.Fields = []index.Indicator{index.PE}
	q.Basis = s.Valuations[1].Basis
	if _, err := d.Valuations(t.Context(), q); !errors.Is(err, index.ErrMissingField) {
		t.Fatal(err)
	}
}
