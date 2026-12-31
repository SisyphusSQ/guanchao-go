package sparkdata_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sparkdata"
)

var haltSelection = gc.Selection{Source: sparkdata.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func knownHalt() sparkdata.HaltQuery {
	return sparkdata.HaltQuery{ID: model.InstrumentID{Market: "CN", Asset: "stock", Venue: "XSHG", Code: "688981"}, Dates: model.DateRange{Start: "2025-09-03", End: "2025-09-09"}, Page: 1, Size: 6}
}

func haltResponse(t *testing.T, status int, body string) (model.Result[sparkdata.ReportedHalt], error) {
	t.Helper()
	trips := 0
	tr := transport(func(r *http.Request) (*http.Response, error) {
		trips++
		if r.Method != "POST" || r.URL.String() != "https://spark-data.cn/v1/data/operations/StockHaltResume" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Fatal("错误的停复牌请求")
		}
		var args, want map[string]any
		if json.NewDecoder(r.Body).Decode(&args) != nil || json.Unmarshal([]byte(`{"parameters":{"stockObject":["688981.SH"],"beginDate":"2025-09-03","endDate":"2025-09-09","pageNo":"1","pageSize":"6"}}`), &want) != nil || !reflect.DeepEqual(args, want) {
			t.Fatal("超出单券单页范围")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
	})
	cfg := sparkdata.Config{Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Minute}}}
	c, err := sparkdata.NewHaltClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	if gc.Check(c, sparkdata.IssuanceEndpoint(), haltSelection, sparkdata.IssuanceQuery{ID: knownHalt().ID, Page: 1, Size: 1}) == nil {
		t.Fatal("未授权增发")
	}
	out, err := gc.Query(t.Context(), c, sparkdata.HaltEndpoint(), haltSelection, knownHalt())
	if trips != 1 {
		t.Fatal("停复牌请求数", trips)
	}
	return out, err
}

const haltRow = `{"stockobject":"object1","stockname":"甲","stockcode":"688981.SH","haltdate":"2025-09-01","resumedate":"2025-09-09","haltcalendardays":"8","halttradingdays":"6","haltreason":"事项甲","extra":1}`

func haltBody(rows ...string) string {
	return `{"meta":{"schema_version":"1","generated_at":"2025-09-17T02:00:00Z","contract":{"currency":"CNY","units":"per_operation_schema"}},"data":{"operation":"StockHaltResume","rows":[` + strings.Join(rows, ",") + `]}}`
}

func TestHaltPeriodsAndGaps(t *testing.T) {
	const zero = `{"stockcode":"688981","haltdate":"2025-09-04","resumedate":"2025-09-04","haltcalendardays":"0","halttradingdays":"0","haltreason":"事项乙"}`
	const missing = `{"stockcode":"688981","haltdate":"2025-09-09","resumedate":null}`
	r, err := haltResponse(t, 200, haltBody(haltRow, zero, missing, strings.Replace(haltRow, ".SH", ".BJ", 1), strings.Replace(haltRow, "2025-09-09", "2025-09-02", 1), strings.Replace(haltRow, `"6"`, `"-1"`, 1), haltRow))
	for _, w := range []error{model.ErrInvalidTime, model.ErrInvalidInstrumentID, model.ErrInvalidValue, sparkdata.ErrHaltHistory, gc.ErrTruncated} {
		if !errors.Is(err, w) {
			t.Fatal(r, err, w)
		}
	}
	if len(r.Records) != 3 || r.Completeness != model.Partial || r.Meta.Collected == nil || r.Meta.Method != model.MethodOnline || *r.Meta.Coverage.Dates != knownHalt().Dates {
		t.Fatal(r, err)
	}
	a, b, c := r.Records[0].Value, r.Records[1].Value, r.Records[2].Value
	if *a.Object != "object1" || a.Halted != "2025-09-01" || a.Resumed != "2025-09-09" || *a.CalendarDays != 8 || *a.TradingDays != 6 || *a.Reason != "事项甲" || *b.TradingDays != 0 || c.TradingDays != nil || c.Reason != nil || c.Resumed != "" {
		t.Fatal(r)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestHaltStatusAndUnits(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{401, "", model.ErrUnauthorized}, {403, "", model.ErrUnauthorized}, {429, "", model.ErrRateLimited},
		{200, haltBody(), model.ErrNotCovered},
		{200, strings.Replace(haltBody(haltRow), "StockHaltResume", "StockShareIssuance", 1), model.ErrProtocol},
		{200, strings.Replace(haltBody(haltRow), `"per_operation_schema"`, `{"halttradingdays":"months"}`, 1), model.ErrUnitMismatch},
		{200, haltBody(haltRow), sparkdata.ErrHaltHistory},
	} {
		r, err := haltResponse(t, tc.status, tc.body)
		if !errors.Is(err, tc.want) || errors.Is(err, gc.ErrTruncated) {
			t.Fatal(r, err, tc.want)
		}
	}
}

func TestHaltPreflight(t *testing.T) {
	tr := transport(func(*http.Request) (*http.Response, error) { t.Fatal("禁止预检出站"); return nil, nil })
	cfg := sparkdata.Config{Transport: tr, Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Hour}}}
	c, err := sparkdata.NewHaltClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	q := knownHalt()
	if _, err := gc.Query(t.Context(), c, sparkdata.HaltEndpoint(), haltSelection, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	other, err := sparkdata.NewClient(cfg)
	if err != nil || gc.Check(other, sparkdata.HaltEndpoint(), haltSelection, q) == nil {
		t.Fatal(err)
	}
	q.ID.Venue = "BJSE"
	q.ID.Code = "839680"
	if err := gc.Check(c, sparkdata.HaltEndpoint(), haltSelection, q); err != nil {
		t.Fatal(err)
	}
	q.Dates.End = "2025-10-09"
	if err := gc.Check(c, sparkdata.HaltEndpoint(), haltSelection, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	q = knownHalt()
	q.Dates.Start = "2010-01-01"
	if err := gc.Check(c, sparkdata.HaltEndpoint(), haltSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}
