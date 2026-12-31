package meoz_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestShareQuery(t *testing.T) {
	const fields = "symbol,name,market,subscription_code,subscription_date,issue_price,listed_date,subscription_limit,ballot_rate,issue_quantity,online_issue_quantity,pe,industry_pe,declaration_date,payment_date"
	const row = `["688555.SH","甲","SH","787555","20251015",12.30,"20251028",12000,1.25e-2,6000000,3400000,20.6,null,"20251017","20251020"]`
	const params = `{"market":"SH","symbols":"688555.SH","startdate":"20251001","enddate":"20251020","listed_date":"20251028","limit":1,"offset":1}`
	q := meoz.NewShareQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "688555"}, Subscriptions: model.DateRange{Start: "2025-10-01", End: "2025-10-20"}, ListedDay: "2025-10-28", Limit: 1, Offset: 1}
	for _, tc := range []struct {
		data  string
		cause error
		n     int
	}{
		{row, meoz.ErrStockHistory, 1},
		{strings.Replace(row, `"20251020"`, "null", 1), model.ErrNotCovered, 1},
		{strings.Replace(row, "20251015", "20251021", 1), model.ErrInvalidTime, 0},
		{strings.Replace(row, "20251028", "20251027", 1), model.ErrInvalidTime, 0},
		{strings.Replace(row, "20251020", "20250930", 1), model.ErrInvalidTime, 0},
		{strings.Replace(row, "688555", "688556", 1), model.ErrInvalidInstrumentID, 0},
		{strings.Replace(row, ".SH", "", 1), model.ErrInvalidInstrumentID, 0},
		{"", model.ErrNotCovered, 0},
	} {
		calls := 0
		tr := historyTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			var sent struct {
				Key     string `json:"apikey"`
				Product string `json:"apiname"`
				Fields  string
				Params  map[string]any
			}
			var expected map[string]any
			if r.URL.String() != "https://hist.meoz.cn:6688/api" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&sent) != nil || sent.Key != "example-key" || sent.Product != "new_share" || sent.Fields != fields || json.Unmarshal([]byte(params), &expected) != nil || !reflect.DeepEqual(sent.Params, expected) {
				t.Fatal("新股请求与核准范围不一致")
			}
			body := `{"code":200,"data":{"fields":["` + strings.ReplaceAll(fields, ",", `","`) + `"],"items":[` + tc.data + `]}}`
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		key := gc.NewTokenSource(gc.AccessToken{Value: "example-key"}, nil)
		c, err := meoz.NewHistoryClient(meoz.HistoryConfig{Token: key, Transport: tr, Products: []meoz.Product{meoz.NewShares}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		if gc.Check(c, meoz.AnnouncementEndpoint(), historySelection, announceQuery) == nil || gc.Check(c, meoz.NameChangeEndpoint(), historySelection, nameQuery()) == nil {
			t.Fatal("权限外溢")
		}
		r, err := gc.Query(t.Context(), c, meoz.NewShareEndpoint(), historySelection, q)
		if calls != 1 || len(r.Records) != tc.n || !errors.Is(err, tc.cause) {
			t.Fatal(r, err, calls)
		}
		if tc.n == 0 {
			continue
		}
		item := r.Records[0]
		if item.Meta.Method != model.MethodOnline || item.Meta.Coverage.Dates.Start != "2025-10-15" || item.Value.DeclarationDate != "2025-10-17" || *item.Value.SubscriptionCode != "787555" || item.Value.PE.Number.String() != "20.6" || item.Value.IndustryPE.Missing != model.MissingEmpty || !errors.Is(err, meoz.ErrPageBoundary) || !errors.Is(err, gc.ErrTruncated) {
			t.Fatal(r, err)
		}
		if tc.data == row && item.Value.PaymentDate != "2025-10-20" || tc.data != row && item.Value.PaymentDate != "" {
			t.Fatal(item)
		}
		b, err := json.Marshal(item.Value.PE)
		if err != nil || strings.Contains(string(b), "unit") {
			t.Fatal(err, string(b))
		}
	}
}

func TestSingleSharePermission(t *testing.T) {
	tr := historyTransport(func(*http.Request) (*http.Response, error) { t.Fatal("预检拒绝仍出站"); return nil, nil })
	q := meoz.NewShareQuery{ID: model.InstrumentID{Market: "CN", Venue: "BJSE", Asset: "stock", Code: "920191"}, Subscriptions: model.DateRange{Start: "2026-04-09", End: "2026-04-09"}}
	for _, prod := range []meoz.Product{meoz.CompanyAnnouncements, meoz.NewShares} {
		c, err := meoz.NewHistoryClient(meoz.HistoryConfig{Transport: tr, Products: []meoz.Product{prod}})
		if err != nil {
			t.Fatal(err)
		}
		if err := gc.Check(c, meoz.NewShareEndpoint(), historySelection, q); (err == nil) != (prod == meoz.NewShares) {
			t.Fatal(prod, err)
		}
		if prod == meoz.NewShares {
			if _, err = gc.Query(t.Context(), c, meoz.NewShareEndpoint(), historySelection, q); !errors.Is(err, model.ErrUnauthorized) {
				t.Fatal(err)
			}
		}
	}
}
