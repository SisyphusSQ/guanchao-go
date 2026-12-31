package sparkdata_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sparkdata"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const op = "StockShareIssuance"
const key = "controlled-private"

func query(t *testing.T, code int, data string) (model.Result[sparkdata.Issuance], error) {
	t.Helper()
	return queryMeta(t, code, data, "2025-10-01T01:00:00Z", `"per_operation_schema"`)
}

func queryMeta(t *testing.T, code int, data, generated, units string) (model.Result[sparkdata.Issuance], error) {
	t.Helper()
	calls := 0
	tr := transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 || r.Method != http.MethodPost || r.URL.String() != "https://spark-data.cn/v1/data/operations/"+op || r.Header.Get("Authorization") != "Bearer "+key {
			t.Fatal("调用范围或次数不符")
		}
		var req struct {
			Parameters struct {
				StockObject      []string
				PageNo, PageSize int
			}
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Parameters.StockObject) != 1 || req.Parameters.StockObject[0] != "301162.SZ" || req.Parameters.PageNo != 2 || req.Parameters.PageSize != 4 {
			t.Fatal("不符合单股单页约定")
		}
		body := `{"meta":{"schema_version":"1","generated_at":"` + generated + `","contract":{"currency":"CNY","units":` + units + `}},"data":{"operation":"StockShareIssuance",` + data + `}}`
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	cfg := sparkdata.Config{Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Transport: tr, Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Hour}}}
	c, err := sparkdata.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	s := gc.Selection{Source: sparkdata.Source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	q := sparkdata.IssuanceQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "301162"}, Page: 2, Size: 4}
	return gc.Query(context.Background(), c, sparkdata.IssuanceEndpoint(), s, q)
}

func TestPartial(t *testing.T) {
	r, err := query(t, 200, `"rows":[{"stockcode":"301162.SZ","eventprocedurecode":"停止实施","issuevol":null,"advancedate":"2025-02-17"},{"stockcode":"600000.SH","issuevol":1},{"stockcode":"301162","advancedate":"2025-02-29"},{"stockcode":"301162","issuevol":12345678901234567,"issueprice":0.1200,"prefplaratioh":2,"sninetproceeds":-1.23,"newsharelistdate":"2025-07-30"}]`)
	if !errors.Is(err, model.ErrPartial) || r.Completeness != model.Partial || len(r.Records) != 2 || r.Meta.Collected == nil {
		t.Fatalf("%v %+v", err, r)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Volume != nil || a.Progress != "停止实施" || a.Proposal != "2025-02-17" || b.Page != 2 || b.Row != 4 || b.Listed != "2025-07-30" || b.ExDate != "" || b.Price.String() != "0.1200" || b.Volume.String() != "12345678901234567" || b.PriorityPerTen.String() != "2" || b.Net.String() != "-1.23" || b.Currency != "CNY" || b.Units != "per_operation_schema" {
		t.Fatal("阶段、时点、单位或精度不符")
	}
	failures := map[string]error{}
	for _, f := range r.Failures {
		failures[f.Object] = f.Err
	}
	if !errors.Is(failures["limit"], gc.ErrTruncated) || !errors.Is(failures["history"], sparkdata.ErrCoverage) || !errors.Is(failures["row.2.stockcode"], model.ErrProtocol) || !errors.Is(failures["row.3.advancedate"], model.ErrInvalidTime) {
		t.Fatalf("%v", failures)
	}
}

func TestEnvelope(t *testing.T) {
	const nested = `"provider_data":{"operation":"StockShareIssuance","raw":{"success":true,"code":"0","data":{"code":200,"data":{"rows":[{"stockcode":"301162","issueprice":0}]}}}}`
	r, err := query(t, 200, nested)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Price.Sign() != 0 || r.Records[0].Value.Volume != nil {
		t.Fatalf("%v %+v", err, r)
	}
	for _, data := range []string{nested + `,"rows":[]`, strings.Replace(nested, "true", "false", 1), strings.Replace(nested, "200", "500", 1), `"rows":null`, `"rows":[],"rows":[]`} {
		if _, err := query(t, 200, data); !errors.Is(err, model.ErrProtocol) {
			t.Errorf("未识别异常响应 %v", err)
		}
	}
	if r, err := query(t, 200, `"rows":[]`); !errors.Is(err, model.ErrNotCovered) || r.Completeness != model.NotCovered {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestContract(t *testing.T) {
	const one = `"rows":[{"stockcode":"301162","issuevol":1}]`
	r, err := queryMeta(t, 200, one, "2025-10-01T01:00:00Z", `{"issuevol":"10k_shares"}`)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.FieldUnits["issuevol"] != "10k_shares" || r.Records[0].Value.Volume.String() != "1" {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := queryMeta(t, 200, one, "2099-10-01T01:00:00Z", "null"); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
	data := `"rows":[` + strings.Repeat(`{"stockcode":"301162","issuevol":3},`, 4) + `{"stockcode":"301162","issuevol":5}]`
	if got, err := query(t, 200, data); !errors.Is(err, gc.ErrTruncated) || len(got.Records) != 4 || got.Records[3].Value.Volume.String() != "3" {
		t.Fatalf("超出页大小 %v", err)
	}
}

func TestStop(t *testing.T) {
	for code, kind := range map[int]error{401: model.ErrUnauthorized, 403: model.ErrUnauthorized, 429: model.ErrRateLimited} {
		if _, err := query(t, code, `"message":"controlled-private"`); !errors.Is(err, kind) || strings.Contains(err.Error(), key) {
			t.Errorf("%d %v", code, err)
		}
	}
}
