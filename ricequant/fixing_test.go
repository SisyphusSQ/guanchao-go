package ricequant_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	rq "github.com/SisyphusSQ/guanchao-go/v2/ricequant"
)

func TestCNYFixingDirection(t *testing.T) {
	for _, v := range []struct {
		base, counter                     model.Currency
		field, rate, qty, per100, reverse string
	}{
		{"JPY", "CNY", "100JPY/CNY", "5.0000", "100", "5.0000", "2000.0000"},
		{"CNY", "KRW", "CNY/KRW", "200", "1", "20000.0000", "0.5000"},
		{"USD", "CNY", "USD/CNY", "6.2500", "1", "625.0000", "16.0000"},
	} {
		var trips int
		raw := fmt.Sprintf(`{"method":"econ.get_cny_reference_rate","start_date":"2025-01-03","end_date":"2025-01-03","fields":"%s","tenor":"spot"}`, v.field)
		body := "\ufeff" + v.field + ",date\r\n" + v.rate + ",2025-01-03\r\n"
		cfg := settings(t, rq.CNYFixings, raw, 200, body, &trips)
		c, err := rq.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		pair := fx.Pair{Base: v.base, Counter: v.counter}
		q := rq.FixingQuery{Pair: pair, Dates: model.DateRange{Start: "2025-01-03", End: "2025-01-03"}}
		result, err := gc.Query(t.Context(), c, rq.FixingEndpoint(), selection, q)
		if err != nil || trips != 1 || result.Completeness != model.Complete || len(result.Records) != 1 {
			t.Fatal(err, result)
		}
		r := result.Records[0]
		want := fx.Key{Kind: fx.CNYFixing, Market: model.MarketCN, Zone: "Asia/Shanghai", Date: q.Dates.Start, Pair: pair, Channel: "econ.get_cny_reference_rate"}
		if r.Value.Key != want || r.Value.Quantity.String() != v.qty || r.Value.Rate.String() != v.rate || r.Value.Field != v.field || r.Meta.Collected == nil || r.Meta.Precision != model.PrecisionDate || r.Meta.Delay != nil || r.Meta.Origin != model.OriginRaw {
			t.Fatal(r)
		}
		f := fx.Format{Pair: pair, Quantity: model.DecimalFromInt(100), Scale: 4}
		x, err := r.Value.Convert(f)
		if err != nil || x.Prices.Rate.String() != v.per100 || x.Inverted || x.Rounded || x.Origin != model.OriginDerived {
			t.Fatal(x, err)
		}
		f.Pair = fx.Pair{Base: v.counter, Counter: v.base}
		x, err = r.Value.Convert(f)
		if err != nil || x.Prices.Rate.String() != v.reverse || !x.Inverted || x.Rounded || x.Prices.Bid != nil || x.Prices.Ask != nil {
			t.Fatal(x, err)
		}
	}
}

var fixingRequest = rq.FixingQuery{Pair: fx.Pair{Base: "JPY", Counter: "CNY"}, Dates: model.DateRange{Start: "2025-01-01", End: "2025-01-10"}}

const fixingBody = `{"method":"econ.get_cny_reference_rate","start_date":"2025-01-01","end_date":"2025-01-10","fields":"100JPY/CNY","tenor":"spot"}`
const fixingCSV = "date,100JPY/CNY\n"

func TestFixingDatesAndPartial(t *testing.T) {
	var trips int
	data := fixingCSV + "2025-01-08,5.0000\n2025-01-07,3\n2025-01-02,4.0000\n2025-01-03,\n2025-01-06,0\n2025-01-07,2\n2025-01-11,1\n2025-01-09,1,2\n\"broken"
	c, err := rq.NewClient(settings(t, rq.CNYFixings, fixingBody, 200, data, &trips))
	if err != nil {
		t.Fatal(err)
	}
	out, err := gc.Query(t.Context(), c, rq.FixingEndpoint(), selection, fixingRequest)
	if trips != 1 || out.Completeness != model.Partial || len(out.Records) != 2 {
		t.Fatal(out, err)
	}
	for _, kind := range []error{model.ErrPartial, model.ErrProtocol, fx.ErrDate, fx.ErrPrice, model.ErrInvalidTime, rq.ErrHistory, gc.ErrTruncated} {
		if !errors.Is(err, kind) {
			t.Fatal(kind, err)
		}
	}
	for i, day := range []model.Date{"2025-01-02", "2025-01-08"} {
		r := out.Records[i]
		if r.Value.Key.Date != day || r.Meta.Coverage.Dates.Start != day || r.Meta.Coverage.Dates.End != day {
			t.Fatal(r)
		}
	}
	var missing []string
	for _, f := range out.Failures {
		if errors.Is(f.Err, model.ErrNotCovered) {
			missing = append(missing, string(f.Coverage.Dates.Start)+"/"+string(f.Coverage.Dates.End))
		}
	}
	if strings.Join(missing, " ") != "2025-01-01/2025-01-01 2025-01-03/2025-01-03 2025-01-04/2025-01-05 2025-01-10/2025-01-10" {
		t.Fatal(missing)
	}
}

func TestFixingRejectsUnsupportedAndEmpty(t *testing.T) {
	for _, tc := range []struct {
		code int
		data string
		want error
	}{
		{200, fixingCSV, model.ErrNotCovered},
		{200, "date,JPY/CNY\n2025-01-03,1\n", model.ErrProtocol},
		{200, "date,100JPY/CNY,CNY/KRW\n", model.ErrProtocol},
		{200, fixingCSV + "2025-01-02,-5\n", fx.ErrPrice},
		{200, fixingCSV + "2025-01-02,\n", model.ErrNotCovered},
		{403, "access denied", model.ErrUnauthorized},
		{429, "limit", model.ErrRateLimited},
	} {
		var trips int
		c, err := rq.NewClient(settings(t, rq.CNYFixings, fixingBody, tc.code, tc.data, &trips))
		if err != nil {
			t.Fatal(err)
		}
		if err := gc.Check(c, rq.StatusEndpoint(), selection, query); err == nil {
			t.Fatal("单券产品误开")
		}
		q := fixingRequest
		q.Pair = fx.Pair{Base: "CNY", Counter: "JPY"}
		if err := gc.Check(c, rq.FixingEndpoint(), selection, q); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal(err)
		}
		r, err := gc.Query(t.Context(), c, rq.FixingEndpoint(), selection, fixingRequest)
		if !errors.Is(err, tc.want) || len(r.Records) != 0 || r.Empty() {
			t.Fatal(tc.want, err, r)
		}
		if tc.code == 403 {
			_, again := gc.Query(t.Context(), c, rq.FixingEndpoint(), selection, fixingRequest)
			if !errors.Is(again, model.ErrUnauthorized) {
				t.Fatal(again)
			}
		}
		if trips != 1 {
			t.Fatal(trips)
		}
	}
}

func TestTruncatedFixingMustNotSelectEarlierDuplicate(t *testing.T) {
	var trips int
	body := fixingCSV + "2025-01-02,4\n2025-01-03,5\n2025-01-03,\"6"
	c, err := rq.NewClient(settings(t, rq.CNYFixings, fixingBody, 200, body, &trips))
	if err != nil {
		t.Fatal(err)
	}
	out, err := gc.Query(t.Context(), c, rq.FixingEndpoint(), selection, fixingRequest)
	if !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, rq.ErrHistory) || len(out.Records) != 1 || out.Records[0].Value.Key.Date != "2025-01-02" {
		t.Fatalf("重复日不可用，有效日数 %d，错误 %v", len(out.Records), err)
	}
}
