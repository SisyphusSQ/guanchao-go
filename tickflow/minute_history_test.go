package tickflow_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	tf "github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

// 上海 2024-01-02 的 09:30、10:30、11:30、14:00、15:00，原数为合成数据。
const historyMinutes = `{"data":{"000008.SZ":{"timestamp":[1704159000000,1704162600000,1704166200000,1704175200000,1704178800000],"open":[10,10,11,10,11],"high":[11,11,11,11,11],"low":[10,10,10,10,10],"close":[10,11,10,11,10],"volume":[0,5,6,7,8],"amount":[0,55,60,77,80.00]}}}`

func queryMinutes(t *testing.T, period stock.Period, body string, status int) (model.Result[stock.ReportedMinuteBar], error) {
	t.Helper()
	resp := reply(body)
	resp.Status = status
	rec := providertest.NewRecorder(time.Time{}, resp)
	q := stock.MinuteHistoryRequest{ID: sz, Date: "2024-01-02", Period: period, Currency: model.CurrencyCNY}
	entries := []stock.MinuteHistoryRequest{q}
	c, err := tf.NewMinuteHistoryClient(tf.MinuteHistoryConfig{Token: gc.NewTokenSource(gc.AccessToken{Value: "fixture-only"}, nil), Confirmed: entries, Transport: transport(func(req *http.Request) (*http.Response, error) {
		v := req.URL.Query()
		if req.Method != "GET" || req.URL.Host != "api.tickflow.org" || req.URL.Path != "/v1/klines/batch" || v.Get("symbols") != "000008.SZ" || v.Get("period") != string(period) || v.Get("adjust") != "none" || v.Get("start_time") != "1704124800000" || v.Get("end_time") != "1704211199999" || req.Header.Get("X-API-Key") != "fixture-only" || strings.Contains(req.URL.String(), "fixture-only") {
			t.Fatal("历史分钟请求范围或凭据位置不正确")
		}
		return rec.RoundTrip(req)
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	entries[0].Date = "2024-01-03"
	if _, err := gc.Query(t.Context(), c, stock.MinuteHistoryEndpoint(), selected, entries[0]); !errors.Is(err, model.ErrNotCovered) || len(rec.Calls()) != 0 {
		t.Fatal("越界请求", err)
	}
	got, err := gc.Query(t.Context(), c, stock.MinuteHistoryEndpoint(), selected, q)
	if len(rec.Calls()) != 1 {
		t.Fatal("未按授权发起单次请求", err)
	}
	return got, err
}

func TestMinuteHistoryRightLabels(t *testing.T) {
	r, err := queryMinutes(t, stock.Minute60, historyMinutes, 200)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnitMismatch) || len(r.Records) != 5 {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if v.From != stock.Minute1 || v.Period != stock.Minute60 || v.Volume.Sign() != 0 || v.AmountUnit != "" || r.Records[4].Value.Amount.String() != "80.00" {
		t.Fatal("上游合成或原数丢失")
	}
	plan, err := cn.Plan(sz.Venue)
	if err != nil {
		t.Fatal(err)
	}
	got, err := stock.AlignMinuteHistory(v.MinuteHistoryRequest, plan, r, stock.EndLabel, "synthetic-end")
	if !errors.Is(err, model.ErrUnitMismatch) || got.Missing != 0 || len(got.Windows) != 4 || len(got.Unplaced) != 0 || len(got.At0930) != 1 || got.At0930[0] != 0 {
		t.Fatal(err, got)
	}
	for i, w := range got.Windows {
		if w.End.Sub(w.Start) != time.Hour || got.Rows[i] != i+1 || !w.End.Equal(r.Records[i+1].Value.At.Time()) {
			t.Fatal(w, got.Rows)
		}
	}
	left, err := stock.AlignMinuteHistory(v.MinuteHistoryRequest, plan, r, stock.StartLabel, "synthetic-start")
	if !errors.Is(err, stock.ErrBarGap) || len(left.At0930) != 0 || left.Rows[0] != 0 || left.Missing != 1 || len(left.Unplaced) != 2 {
		t.Fatal(err, left)
	}
	if _, err := stock.AlignMinuteHistory(v.MinuteHistoryRequest, plan, r, stock.EndLabel, " "); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("不得猜测方向", err)
	}
}

func TestMinuteHistoryCoverage(t *testing.T) {
	empty, err := queryMinutes(t, stock.Minute1, `{"data":{"000008.SZ":{"timestamp":[],"open":[],"high":[],"low":[],"close":[],"volume":[],"amount":[]}}}`, 200)
	if err != nil || !empty.Empty() {
		t.Fatal(err, empty)
	}
	r, err := queryMinutes(t, stock.Minute60, historyMinutes, 200)
	if len(r.Records) == 0 {
		t.Fatal(err)
	}
	plan, err := cn.Plan(sz.Venue)
	if err != nil {
		t.Fatal(err)
	}
	meta := r.Meta
	q := r.Records[0].Value.MinuteHistoryRequest
	start := r.Records[0].Value.At.Time().Add(24 * time.Hour)
	meta.Coverage = model.Coverage{Market: sz.Market, Times: &model.TimeRange{Start: start, End: start.Add(time.Hour)}}
	r.Records[0].Meta = &meta
	if _, err := stock.AlignMinuteHistory(q, plan, r, stock.EndLabel, "synthetic-end"); !errors.Is(err, model.ErrInvalidResult) {
		t.Fatal("跨日行级时段", err)
	}
}

func TestMinuteHistoryErrors(t *testing.T) {
	change := func(a, b string) string { return strings.Replace(historyMinutes, a, b, 1) }
	for _, tc := range []struct {
		name, body string
		status, n  int
		want       error
	}{
		{"code", change("000008.SZ", "000008.SH"), 200, 0, model.ErrProtocol},
		{"period", change(`"timestamp"`, `"period":"5m","timestamp"`), 200, 0, model.ErrProtocol},
		{"adjust", change(`"timestamp"`, `"adjust":"front","timestamp"`), 200, 0, model.ErrProtocol},
		{"duplicates", change("1704175200000", "1704178800000"), 200, 3, gc.ErrKeyConflict},
		{"next_day", change("1704175200000", "1704211200000"), 200, 4, model.ErrInvalidTime},
		{"quantity", change("0,5,6,7,8", "0,5,-6,7,8"), 200, 4, model.ErrInvalidValue},
		{"unreported", `{"data":{}}`, 200, 0, model.ErrNotCovered},
		{"denied", "", 403, 0, model.ErrUnauthorized},
		{"limited", "", 429, 0, model.ErrRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := queryMinutes(t, stock.Minute1, tc.body, tc.status)
			if !errors.Is(err, tc.want) || len(r.Records) != tc.n {
				t.Fatal(err, r)
			}
		})
	}
}
