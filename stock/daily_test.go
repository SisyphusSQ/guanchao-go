package stock_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func request() stock.DailyRequest {
	return stock.DailyRequest{
		ID:    model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"},
		Dates: model.DateRange{Start: "2000-01-31", End: "2000-02-02"},
	}
}

func num(v int64, unit model.Unit, currency model.Currency) model.Value {
	n := model.DecimalFromInt(v)
	return model.Value{Number: &n, Unit: unit, Currency: currency}
}

func row(day model.Date) stock.DailyInput {
	turn := num(250, model.UnitBasisPoint, "")
	return stock.DailyInput{ID: request().ID, Date: day, Version: "sample-1", Status: stock.Final, Basis: stock.Unadjusted,
		Open: num(1200, model.UnitCent, model.CurrencyCNY), High: num(1300, model.UnitCent, model.CurrencyCNY),
		Low: num(1100, model.UnitCent, model.CurrencyCNY), Close: num(1250, model.UnitCent, model.CurrencyCNY),
		Volume: num(4, model.UnitLot, ""), Amount: num(1, model.UnitTenThousand, model.CurrencyCNY),
		Lot: &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(200)}, Turnover: &turn}
}

func TestNormalize(t *testing.T) {
	raw := row("2000-02-29")
	bar, err := stock.NormalizeDaily(raw)
	if err != nil {
		t.Fatal(err)
	}
	if bar.ID != raw.ID || bar.Date != raw.Date || bar.Version != "sample-1" || bar.Basis != stock.Unadjusted || bar.Status != stock.Final {
		t.Fatal("identity or basis lost")
	}
	for _, tc := range []struct {
		c             model.Conversion
		before, after string
		unit          model.Unit
	}{
		{bar.Open, "1200", "12.00", model.UnitCurrency}, {bar.High, "1300", "13.00", model.UnitCurrency},
		{bar.Low, "1100", "11.00", model.UnitCurrency}, {bar.Close, "1250", "12.50", model.UnitCurrency},
		{bar.Volume, "4", "800", model.UnitShare}, {bar.Amount, "1", "10000", model.UnitCurrency}, {*bar.Turnover, "250", "0.0250", model.UnitRatio},
	} {
		if tc.c.Source.Number.String() != tc.before || tc.c.Normalized.Number.String() != tc.after || tc.c.Normalized.Unit != tc.unit {
			t.Errorf("expected %s -> %s %s: %+v", tc.before, tc.after, tc.unit, tc.c)
		}
	}
	if bar.Amount.Normalized.Currency != model.CurrencyCNY || bar.Volume.Spec.Multiplier.String() != "200" {
		t.Fatal("lost evidence")
	}
	raw.Lot.Multiplier = model.DecimalFromInt(10)
	*raw.Close.Number = model.Decimal{}
	if bar.Volume.Spec.Multiplier.String() != "200" || bar.Close.Source.Number.Sign() == 0 {
		t.Fatal("source pointers escaped")
	}
	raw = row("2000-02-29")
	raw.Volume = num(0, model.UnitShare, "")
	raw.Amount = num(0, model.UnitCurrency, model.CurrencyCNY)
	raw.Turnover = nil
	raw.Status = stock.Provisional
	bar, err = stock.NormalizeDaily(raw)
	if err != nil || bar.Status != stock.Provisional || bar.Volume.Normalized.Number.Sign() != 0 || bar.Turnover != nil {
		t.Fatalf("provisional with zeros: %v", err)
	}
}

func TestRejectUnknownOrContradictoryInputs(t *testing.T) {
	for _, tc := range []struct {
		field      string
		invalidate func(*stock.DailyInput)
		want       error
	}{
		{"id", func(v *stock.DailyInput) { v.ID.Asset = model.AssetIndex }, model.ErrInvalidInstrumentID},
		{"date", func(v *stock.DailyInput) { v.Date = "1900-02-29" }, model.ErrInvalidTime},
		{"basis", func(v *stock.DailyInput) { v.Basis = "" }, model.ErrData},
		{"basis", func(v *stock.DailyInput) { v.Basis = stock.Adjusted }, model.ErrUnsupported},
		{"status", func(v *stock.DailyInput) { v.Status = "" }, model.ErrInvalidValue},
		{"low", func(v *stock.DailyInput) { v.Low = num(1210, model.UnitCent, model.CurrencyCNY) }, model.ErrInvalidValue},
		{"high", func(v *stock.DailyInput) { v.High = num(1230, model.UnitCent, model.CurrencyCNY) }, model.ErrInvalidValue},
		{"open", func(v *stock.DailyInput) { v.Open.Number = nil }, model.ErrInvalidValue},
		{"close", func(v *stock.DailyInput) { v.Close.Unit = "" }, model.ErrInvalidUnit},
		{"volume", func(v *stock.DailyInput) { v.Lot = nil }, model.ErrMissingMultiplier},
		{"volume", func(v *stock.DailyInput) { v.Volume.Unit = model.UnitContract; v.Lot.Per = model.UnitContract }, model.ErrUnitMismatch},
		{"amount", func(v *stock.DailyInput) { v.Amount.Currency = model.CurrencyUSD }, model.ErrInvalidCurrency},
		{"amount", func(v *stock.DailyInput) { v.Amount.Number = nil; v.Amount.Missing = model.MissingPlaceholder }, model.ErrInvalidValue},
		{"amount", func(v *stock.DailyInput) { v.Amount = num(-1, model.UnitCurrency, model.CurrencyCNY) }, model.ErrInvalidValue},
		{"turnover", func(v *stock.DailyInput) { v.Turnover.Unit = model.UnitShare }, model.ErrUnitMismatch},
	} {
		t.Run(tc.field, func(t *testing.T) {
			in := row("2000-02-01")
			tc.invalidate(&in)
			_, err := stock.NormalizeDaily(in)
			var at *stock.FieldError
			if !errors.As(err, &at) || at.Field != tc.field || !errors.Is(err, tc.want) {
				t.Fatalf("error %v at %v", err, at)
			}
		})
	}
}

func TestOwnSeries(t *testing.T) {
	q := request()
	start, end := q.Dates.Start, q.Dates.End
	rows := []stock.DailyInput{row(end), row(start), row(start)}
	rows[0].Status = stock.Provisional
	sel := guanchao.Selection{Source: "archive", Method: model.MethodCustom}
	s, err := stock.NewDailySource(sel.Source, stock.DailySeries{ID: q.ID, Dates: q.Dates, Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	*rows[0].Close.Number = model.Decimal{}
	c := guanchao.NewClient()
	if err := s.Register(c); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	page, err := guanchao.QueryPage(ctx, c, stock.DailyEndpoint(), sel, q, "")
	if err != nil {
		t.Fatal(err)
	}
	*page.Result.Records[0].Value.Open.Number = model.Decimal{}
	query := func(r stock.DailyRequest) (stock.DailyResult, error) { return stock.QueryDaily(ctx, c, sel, r) }
	out, err := query(q)
	if err != nil || len(out.Result.Records) != 2 || len(out.Duplicates) != 1 || out.Result.Records[0].Value.Date != start || out.ExpectedChecked {
		t.Fatalf("snapshot: %v %+v", err, out)
	}
	q.Order = stock.Descending
	q.Expected = []model.Date{start, "2000-02-01", end}
	out, err = query(q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, stock.ErrMissingDay) || !out.ExpectedChecked || !slices.Equal(out.Gaps, []model.Date{"2000-02-01"}) {
		t.Fatalf("gap: %v %+v", err, out)
	}
	if len(out.Result.Records) != 2 || out.Result.Records[0].Value.Date != end || out.Result.Records[0].Value.Status != stock.Provisional {
		t.Fatal("descending, no synthetic row")
	}
	if f := out.Result.Failures[0]; *f.Instrument != q.ID || f.Coverage.Dates.Start != "2000-02-01" || f.Coverage.Dates.End != "2000-02-01" {
		t.Fatal("wrong gap location")
	}
	one := func(d model.Date, expected []model.Date) stock.DailyRequest {
		return stock.DailyRequest{ID: q.ID, Dates: model.DateRange{Start: d, End: d}, Expected: expected}
	}
	out, err = query(one(start, []model.Date{start}))
	if err != nil || len(out.Result.Records) != 1 || out.Result.Records[0].Value.Date != start || !out.ExpectedChecked {
		t.Fatalf("single day: %v", err)
	}
	out, err = query(one("2000-02-01", []model.Date{}))
	if err != nil || !out.Result.Empty() || !out.ExpectedChecked {
		t.Fatalf("confirmed empty: %v", err)
	}
	out, err = query(one("2000-02-01", nil))
	if err != nil || !out.Result.Empty() || out.ExpectedChecked {
		t.Fatal("claimed calendar check")
	}
	if _, err := query(one(end, []model.Date{})); !errors.Is(err, stock.ErrUnexpectedDay) {
		t.Fatalf("unexpected day: %v", err)
	}
	if _, err := query(one("2000-02-03", nil)); !errors.Is(err, model.ErrNotCovered) {
		t.Fatalf("outside: %v", err)
	}
	other := q
	other.ID.Code = "000002"
	out, err = query(other)
	if !errors.Is(err, model.ErrNotCovered) || out.Result.Empty() {
		t.Fatalf("unknown security: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := stock.QueryDaily(canceled, c, sel, q); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

type fetch func(context.Context, stock.DailyRequest, string) (guanchao.Page[stock.DailyInput], error)

func (f fetch) FetchPage(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
	return f(ctx, q, cursor)
}

func client(t *testing.T, f fetch) (*guanchao.Client, guanchao.Selection) {
	t.Helper()
	c := guanchao.NewClient()
	sel := guanchao.Selection{Source: "pages", Method: model.MethodCustom}
	id := request().ID
	scope := guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "day"}
	if err := guanchao.Register(c, stock.DailyEndpoint(), sel.Source, sel.Method, []guanchao.Scope{scope}, f); err != nil {
		t.Fatal(err)
	}
	return c, sel
}

func page(q stock.DailyRequest, values ...stock.DailyInput) guanchao.Page[stock.DailyInput] {
	r := model.Result[stock.DailyInput]{Meta: model.Provenance{Source: "pages", Method: model.MethodCustom, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}}, Completeness: model.Complete}
	for _, v := range values {
		r.Records = append(r.Records, model.Record[stock.DailyInput]{Value: v})
	}
	return guanchao.Page[stock.DailyInput]{Result: r}
}

func TestOverlapConflict(t *testing.T) {
	q := request()
	first, last := row(q.Dates.Start), row(q.Dates.End)
	corrected := row(q.Dates.End)
	corrected.Close = num(1249, model.UnitCent, model.CurrencyCNY)
	c, sel := client(t, func(_ context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
		p := page(q, last, first)
		switch cursor {
		case "":
			p.Next = "two"
		case "two":
			p = page(q, first, corrected)
			p.Next = "three"
		case "three":
			p = page(q, corrected, last)
		default:
			t.Fatal("unexpected cursor")
		}
		if cursor != "" {
			delay := time.Minute
			p.Result.Meta.Delay = &delay
		}
		return stock.LimitDailyPage(p, 2, cursor == "three")
	})
	out, err := stock.QueryDaily(context.Background(), c, sel, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, stock.ErrConflict) || errors.Is(err, stock.ErrSourceLimit) || out.Result.Validate() != nil {
		t.Fatalf("error: %v", err)
	}
	if len(out.Result.Records) != 1 || out.Result.Records[0].Value.Date != first.Date || out.Result.Records[0].Value.MaxRows != 2 ||
		len(out.Duplicates) != 3 || len(out.Conflicts) != 1 || len(out.Conflicts[0].Records) != 2 {
		t.Fatalf("arbitrated conflict: %+v", out)
	}
	records := out.Conflicts[0].Records
	if records[0].Value.Close.Source.Number.String() != "1250" || records[1].Value.Close.Source.Number.String() != "1249" ||
		records[1].Meta == nil || records[1].Meta.Delay == nil {
		t.Fatal("lost conflict evidence")
	}
	if _, err := json.Marshal(out); err != nil {
		t.Fatal(err)
	}
}

func TestCapOrInterrupted(t *testing.T) {
	for _, stop := range []bool{false, true} {
		c, sel := client(t, func(_ context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
			if cursor != "" {
				return guanchao.Page[stock.DailyInput]{}, model.ErrUnauthorized
			}
			p := page(q, row(q.Dates.End))
			if stop {
				p.Next = "more"
			}
			return stock.LimitDailyPage(p, 1, false)
		})
		want := stock.ErrSourceLimit
		if stop {
			want = model.ErrUnauthorized
		}
		out, err := stock.QueryDaily(context.Background(), c, sel, request())
		if !errors.Is(err, model.ErrPartial) || !errors.Is(err, want) || len(out.Result.Records) != 1 || out.Result.Records[0].Value.MaxRows != 1 {
			t.Fatalf("limit: %v %+v", err, out)
		}
	}
}

func TestFullNumberedPageWithMore(t *testing.T) {
	c, sel := client(t, func(_ context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
		n, err := guanchao.PageNumber(cursor)
		if err != nil {
			return guanchao.Page[stock.DailyInput]{}, err
		}
		day := q.Dates.Start
		if n == 2 {
			day = q.Dates.End
		}
		p := page(q, row(day))
		p.Info = guanchao.PageInfo{Number: n, More: n == 1}
		return stock.LimitDailyPage(p, 1, n == 2)
	})
	out, err := stock.QueryDaily(context.Background(), c, sel, request())
	if err != nil || len(out.Result.Records) != 2 || out.Result.Completeness != model.Complete {
		t.Fatalf("source limit hid the next numbered page: %v", err)
	}
}

func TestRejectBadSource(t *testing.T) {
	q := request()
	for _, tc := range []struct {
		name   string
		change func(*model.Record[stock.DailyInput])
		cause  error
	}{
		{"id", func(r *model.Record[stock.DailyInput]) { r.Value.ID.Code = "000002" }, model.ErrProtocol},
		{"date", func(r *model.Record[stock.DailyInput]) { r.Value.Date = "2000-02-03" }, model.ErrProtocol},
		{"basis", func(r *model.Record[stock.DailyInput]) { r.Value.Basis = stock.Adjusted }, stock.ErrPriceBasis},
		{"volume", func(r *model.Record[stock.DailyInput]) { r.Value.Lot = nil }, model.ErrMissingMultiplier},
		{"provenance", func(r *model.Record[stock.DailyInput]) {
			meta := page(q).Result.Meta
			meta.Coverage.Dates.End = q.Dates.Start
			r.Meta = &meta
		}, model.ErrInvalidResult},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, sel := client(t, func(_ context.Context, q stock.DailyRequest, _ string) (guanchao.Page[stock.DailyInput], error) {
				p := page(q, row(q.Dates.Start), row(q.Dates.End))
				tc.change(&p.Result.Records[1])
				return p, nil
			})
			out, err := stock.QueryDaily(context.Background(), c, sel, q)
			var field *stock.FieldError
			if !errors.Is(err, tc.cause) || !errors.Is(err, model.ErrPartial) || !errors.As(err, &field) || field.Field != tc.name ||
				len(out.Result.Records) != 1 || out.Result.Failures[0].Object != tc.name {
				t.Fatalf("bad response: %v %+v", err, out)
			}
		})
	}
}

func TestDailyFailureNeedsRowIdentity(t *testing.T) {
	q := request()
	q.Expected = []model.Date{q.Dates.Start, "2000-02-01", q.Dates.End}
	c, sel := client(t, func(_ context.Context, q stock.DailyRequest, _ string) (guanchao.Page[stock.DailyInput], error) {
		p := page(q, row(q.Dates.Start))
		p.Result.Completeness = model.Partial
		span := func(a, b model.Date) model.Coverage {
			return model.Coverage{Market: q.ID.Market, Dates: &model.DateRange{Start: a, End: b}}
		}
		first, last := q.Expected[1], q.Expected[2]
		marked := model.NewError(model.ErrData, stock.ErrInvalidDailyRow)
		p.Result.Failures = []model.Failure{
			{Coverage: span(first, first), Err: marked},
			{Instrument: &q.ID, Coverage: span(first, last), Err: marked},
			{Instrument: &q.ID, Coverage: span(last, last), Err: model.NewError(model.ErrData, model.ErrInvalidValue)},
		}
		return p, nil
	})
	out, err := stock.QueryDaily(context.Background(), c, sel, q)
	if !errors.Is(err, stock.ErrMissingDay) || !slices.Equal(out.Gaps, q.Expected[1:]) {
		t.Fatalf("failure without a confirmed row hid a gap: %v", err)
	}
}

func TestDailyRoute(t *testing.T) {
	c, sel := client(t, func(context.Context, stock.DailyRequest, string) (guanchao.Page[stock.DailyInput], error) {
		t.Fatal("invalid request reached provider")
		return guanchao.Page[stock.DailyInput]{}, nil
	})
	q := request()
	ep := stock.DailyEndpoint()
	*ep = guanchao.Endpoint[stock.DailyRequest, stock.DailyInput]{}
	if err := guanchao.Check(c, stock.DailyEndpoint(), sel, q); err != nil {
		t.Fatal("endpoint overwritten")
	}
	q.Expected = []model.Date{q.Dates.Start, q.Dates.Start}
	if _, err := stock.QueryDaily(context.Background(), c, sel, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("duplicate day: %v", err)
	}
	q = request()
	q.Dates.Start, q.Dates.End = q.Dates.End, q.Dates.Start
	if _, err := stock.QueryDaily(context.Background(), c, sel, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("reverse dates: %v", err)
	}
}

func TestFailWithoutFalseEmpty(t *testing.T) {
	for _, test := range []struct {
		name  string
		reply func(stock.DailyRequest) guanchao.Page[stock.DailyInput]
		want  error
	}{
		{"adjusted", func(q stock.DailyRequest) guanchao.Page[stock.DailyInput] {
			v := row(q.Dates.Start)
			v.Basis = stock.Adjusted
			return page(q, v)
		}, stock.ErrPriceBasis},
		{"derived-empty", func(q stock.DailyRequest) guanchao.Page[stock.DailyInput] {
			p := page(q)
			p.Result.Meta.Origin = model.OriginDerived
			return p
		}, model.ErrProtocol},
		{"failure-for-other-security", func(q stock.DailyRequest) guanchao.Page[stock.DailyInput] {
			p := page(q)
			wrong := q.ID
			wrong.Code = "000002"
			p.Result.Completeness = model.Failed
			p.Result.Failures = []model.Failure{{Instrument: &wrong, Coverage: p.Result.Meta.Coverage, Err: model.NewError(model.ErrData, nil)}}
			return p
		}, model.ErrProtocol},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, sel := client(t, func(_ context.Context, q stock.DailyRequest, _ string) (guanchao.Page[stock.DailyInput], error) {
				return test.reply(q), nil
			})
			out, err := stock.QueryDaily(context.Background(), c, sel, request())
			if !errors.Is(err, test.want) || len(out.Result.Records) > 0 || out.Result.Empty() {
				t.Fatalf("false success: %v %+v", err, out)
			}
		})
	}
}

func TestDailyCollectionTime(t *testing.T) {
	q := request()
	bar := row(q.Dates.Start)
	bar.Status = stock.Provisional
	series := stock.DailySeries{ID: q.ID, Dates: q.Dates, Rows: []stock.DailyInput{bar}}
	if _, err := stock.NewCollectedDailySource("timed", model.Instant{}, series); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal("空时刻不能当作取得证据", err)
	}
	received, err := model.ParseInstant("2000-02-03T17:00:00.050+08:00")
	if err != nil {
		t.Fatal(err)
	}
	source, err := stock.NewCollectedDailySource("timed", received, series)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := stock.NewDailySource("undated", series)
	if err != nil {
		t.Fatal(err)
	}
	const env = guanchao.Server | guanchao.Scheduled
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	for _, s := range []*stock.DailySource{source, legacy} {
		if err := s.RegisterFor(client, env); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) *model.Instant {
		t.Helper()
		r, err := stock.QueryDaily(t.Context(), client, guanchao.Selection{Source: name, Method: model.MethodCustom}, q)
		if err != nil || len(r.Result.Records) != 1 || r.Result.Records[0].Value.Status != stock.Provisional {
			t.Fatal("采集证据不改变日线状态", err)
		}
		return r.Result.Meta.Collected
	}
	if read("undated") != nil {
		t.Fatal("未给出取得时间，不能使用查询时刻")
	}
	at := read("timed")
	if at == nil || *at != received {
		t.Fatal("丢失原始时区或小数位", at)
	}
	*at = model.Instant{}
	if again := read("timed"); again == nil || *again != received {
		t.Fatal("返回的元数据修改了只读快照")
	}
}
