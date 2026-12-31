package reliability_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

// 合成 2024-01-02 和 03 两个交易日。绝不将测试数据交给真实服务器。
const series = `{"data":{"000001.SZ":{"timestamp":[1704124800000,1704211200000],"open":[10,11],"high":[11,11],"low":[9,10],"close":[10,10],"volume":[5,7],"amount":[5000.11,7000.00]}}}`

func controlledDaily(t *testing.T, body string) *gc.Client {
	t.Helper()
	tr := transport(func(*http.Request) (*http.Response, error) {
		r := response(200, body)
		r.Header = http.Header{"Content-Type": {"application/json"}}
		return r, nil
	})
	c, err := tickflow.NewClient(tickflow.Config{Transport: tr, ConfirmedCNY: []model.InstrumentID{instrument}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func readSeries(c *gc.Client) (model.Result[stock.DailyInput], error) {
	return gc.Query(context.Background(), c, stock.DailyEndpoint(), gc.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}, stock.DailyRequest{ID: instrument, Dates: model.DateRange{Start: "2024-01-02", End: "2024-01-03"}})
}

func TestProtocolChange(t *testing.T) {
	for _, tc := range []struct {
		name, match, replacement, object string
		kind                             error
		keep                             int
	}{
		{"missing", `"open":[10,11],`, "", "response.open", model.ErrProtocol, 0},
		{"renamed", `"amount"`, `"turnover"`, "response.amount", model.ErrProtocol, 0},
		{"column-type", `[5,7]`, `{"0":5,"1":7}`, "response.volume", model.ErrProtocol, 0},
		{"column-length", `[9,10]`, `[9]`, "response.low", model.ErrProtocol, 0},
		{"time-in-seconds", "1704211200000", "1704211200", "response.timestamp", model.ErrProtocol, 0},
		{"price-basis", `"low":`, `"adjust":"forward","low":`, "response.adjust", model.ErrProtocol, 0},
		{"price-unit", `"open":`, `"price_unit":"cent","open":`, "response.price_unit", model.ErrProtocol, 0},
		{"quantity-unit", `"volume":`, `"volume_unit":"share","volume":`, "response.volume_unit", model.ErrProtocol, 0},
		{"amount-unit", `"amount":`, `"amount_unit":"thousand","amount":`, "response.amount_unit", model.ErrProtocol, 0},
		{"cell-type", "5000.11", `"` + marker + `"`, "amount", model.ErrData, 1},
		{"scale-overflow", "5000.11", "5000.1234567890123456789", "amount", model.ErrData, 1},
		{"empty-body", series, "", "response", model.ErrParse, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := readSeries(controlledDaily(t, strings.Replace(series, tc.match, tc.replacement, 1)))
			checkChain(t, err)
			safe(t, r.Failures)
			state := model.Failed
			if tc.keep > 0 {
				state = model.Partial
			}
			if !errors.Is(err, tc.kind) || r.Completeness != state || r.Meta.Source != tickflow.Source || len(r.Records) != tc.keep || len(r.Failures) != 1 || r.Failures[0].Object != tc.object {
				t.Fatalf("source=%s state=%s rows=%d failures=%v err=%v", r.Meta.Source, r.Completeness, len(r.Records), r.Failures, err)
			}
			if tc.keep > 0 && (r.Records[0].Value.Date != "2024-01-03" || r.Failures[0].Coverage.Dates.Start != "2024-01-02") {
				t.Fatal("未隔离到异常日")
			}
			if tc.name == "scale-overflow" && !errors.Is(err, model.ErrDecimalOverflow) {
				t.Fatal("精度超限被掩盖")
			}
		})
	}
}

func TestProtocolIsolation(t *testing.T) {
	// 调用方撤下异常路径，不自动切源。另一个此前获准的来源仍可查询。
	paused := gc.NewClient(gc.WithEnvironment(gc.Server | gc.Scheduled))
	if _, err := readSeries(paused); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("停用后仍可选", err)
	}
	other := client(t, gc.HTTPConfig{Transport: transport(func(*http.Request) (*http.Response, error) { return response(200, "other"), nil })})
	if err := query(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	// 独立核对后再注册。无关增列和源内精确高位不能导致拒绝或舍入。
	changed := strings.Replace(series, `"open":`, `"volume_unit":null,"optional":{"new":null},"adjust":"none","open":`, 1)
	const exact = "9007199254740993.123456789012345678"
	r, err := readSeries(controlledDaily(t, strings.Replace(changed, "5000.11", exact, 1)))
	if err != nil || r.Completeness != model.Complete || len(r.Records) != 2 || r.Records[0].Value.Amount.Number.String() != exact {
		t.Fatalf("恢复失败 %s %v", r.Completeness, err)
	}
}

func TestEmptyReport(t *testing.T) {
	for _, tc := range []struct {
		body  string
		state model.Completeness
	}{
		{`{"data":{}}`, model.NotCovered},
		{`{"data":{"000001.SZ":{"timestamp":[],"open":[],"high":[],"low":[],"close":[],"volume":[],"amount":[]}}}`, model.Complete},
	} {
		r, err := readSeries(controlledDaily(t, tc.body))
		if r.Completeness != tc.state || len(r.Records) != 0 || len(r.Failures) != 0 || (tc.state == model.NotCovered && !errors.Is(err, model.ErrNotCovered)) || (tc.state == model.Complete && err != nil) {
			t.Fatalf("空集与未覆盖 %s %v", r.Completeness, err)
		}
	}
}
