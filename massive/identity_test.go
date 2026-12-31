package massive_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/massive"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestDeliveryIdentity(t *testing.T) {
	q := gold
	for _, row := range []string{
		strings.Replace(current, "XCEC", "XNYM", 1), strings.Replace(current, "single", "combo", 1),
		strings.Replace(current, "GCJ6", "GCJ5", 1), strings.Replace(current, "2026-01-07", "2026-01-08", 1),
		strings.Replace(current, "2026-04-28", "2036-04-29", 1), strings.Replace(current, "2026-04-28", "2026-03-31", 1),
	} {
		c := client(t, config(func(*http.Request) (int, string) { return 200, envelope(row) }))
		r, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, q)
		if !errors.Is(err, model.ErrData) || len(r.Records) > 0 {
			t.Fatal(row, r, err)
		}
	}
	for _, s := range []struct {
		q         massive.Query
		row, unit string
	}{
		{q, current, "troy_ounce"},
		{massive.Query{Ticker: "HGJ6", Day: q.Day, Delivery: q.Delivery}, strings.ReplaceAll(current, "GC", "HG"), "pound"},
		{massive.Query{Ticker: "CLF6", Day: "2025-12-01", Delivery: "2026-01"},
			strings.NewReplacer("CLK0", "CLF6", "2020-04-20", "2025-12-01", "2020-04-21", "2025-12-19", `"type":null`, `"type":"single"`, `"provider_id":null`, `"provider_id":"example"`).Replace(history), "barrel"},
	} {
		c := client(t, config(func(*http.Request) (int, string) { return 200, envelope(s.row) }))
		r, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, s.q)
		if err != nil || len(r.Records) != 1 || r.Records[0].Value.Per != s.unit {
			t.Fatal(r, err)
		}
	}
	c := client(t, config(func(*http.Request) (int, string) { t.Fatal("非法年月不能取数"); return 0, "" }))
	for _, q.Delivery = range []string{"2026-01", "2029-04", "2026-13", "26-04"} {
		if _, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, q); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
	}
}

func TestUncertainContractStops(t *testing.T) {
	for _, body := range []string{
		strings.Replace(envelope(current), `"last_trade_date":"2026-04-28"`, `"last_trade_date":null`, 1),
		strings.Replace(envelope(current), `"single"`, `null`, 1),
		strings.Replace(envelope(current), `"status"`, `"next_url":"https://not-used.invalid/?key=hidden","status"`, 1),
	} {
		calls := 0
		c := client(t, config(func(*http.Request) (int, string) { calls++; return 200, body }))
		a, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, gold)
		if !errors.Is(err, model.ErrPartial) || len(a.Records) != 1 || errors.Is(err, gc.ErrTruncated) != strings.Contains(body, "next_url") {
			t.Fatal(a, err)
		}
		b, err := json.Marshal(a)
		if err != nil || strings.Contains(string(b), "hidden") || json.Unmarshal(b, &a) != nil {
			t.Fatal(err)
		}
		if _, err = gc.Query(t.Context(), c, massive.SessionEndpoint(), choice, a.Records[0].Value); !errors.Is(err, model.ErrNotCovered) || calls != 1 {
			t.Fatal(err, calls)
		}
	}
}

func TestBarFields(t *testing.T) {
	body := envelope(history)
	c := client(t, config(func(*http.Request) (int, string) { return 200, body }))
	a, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, crude)
	if err != nil {
		t.Fatal(err)
	}
	item := a.Records[0].Value
	body = strings.NewReplacer("OK", "DELAYED", "-34.80", "null", `"volume":42`, `"volume":0`, `"transactions":39`, `"transactions":-1`).Replace(envelope(oil))
	r, err := gc.Query(t.Context(), c, massive.SessionEndpoint(), choice, item)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrData) || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if v.Settlement != nil || v.Transactions != nil || v.Volume == nil || *v.Volume != 0 || v.Close.String() != "-33.101" || !v.Delayed {
		t.Fatal(v)
	}
	for _, row := range []string{
		strings.Replace(oil, "CLK0", "CLM0", 1), strings.Replace(oil, "2020-04-20", "2020-04-19", 1),
		strings.Replace(oil, "1587333600000000000", "1767740400000000000", 1),
	} {
		body = envelope(row)
		r, err = gc.Query(t.Context(), c, massive.SessionEndpoint(), choice, item)
		if !errors.Is(err, model.ErrData) || len(r.Records) > 0 {
			t.Fatal(row, r, err)
		}
	}
}

func TestSettlementChronology(t *testing.T) {
	body := envelope(current)
	calls := 0
	c := client(t, config(func(*http.Request) (int, string) { calls++; return 200, body }))
	r, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, gold)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(err)
	}
	item := r.Records[0].Value
	later := model.Date("2026-04-30")
	item.SettlementDate = &later
	if err := gc.Check(c, massive.SessionEndpoint(), choice, item); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []model.Date{"2023-04-28", "2025-12-30"} {
		body = strings.Replace(envelope(current), `"settlement_date":"2026-04-28"`, `"settlement_date":"`+string(bad)+`"`, 1)
		if _, err := gc.Query(t.Context(), c, massive.ContractEndpoint(), choice, gold); !errors.Is(err, model.ErrData) {
			t.Errorf("档案接受 %s, err=%v", bad, err)
		}
		item.SettlementDate = &bad
		if err := gc.Check(c, massive.SessionEndpoint(), choice, item); !errors.Is(err, model.ErrInvalidRequest) {
			t.Errorf("行情接受 %s, err=%v", bad, err)
		}
	}
	if calls != 3 {
		t.Fatal(calls)
	}
}
