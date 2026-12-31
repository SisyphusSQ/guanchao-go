package meoz_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var levelID = model.InstrumentID{Market: "CN", Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}

const printRow = `["000001","20240102","093000123",9007199254740993,"T","","B",0,10,12.25,20,245.00]`
const cancelRow = `["000001","20240102","093000123",9007199254740993,"X","C","",10,0,0,30,0]`

func levelPage(more bool, rows ...string) string {
	next := "null"
	if more {
		next = `"private-page-token"`
	}
	return fmt.Sprintf(`{"code":200,"data":{"tradedate":"20240102","page_size":2,"fields":["symbol","tradedate","time","trade_id","trade_code","order_code","bs_flag","bid_order_id","ask_order_id","price","volume","amount"],"has_more":%t,"next_cursor":%s,"items":[%s]}}`, more, next, strings.Join(rows, ","))
}

func readLevel(t *testing.T, maxPages int, replies ...string) (model.Result[stock.TradeDetail], error) {
	t.Helper()
	calls := 0
	tr := historyTransport(func(r *http.Request) (*http.Response, error) {
		var req struct {
			Key     string `json:"apikey"`
			Product string `json:"apiname"`
			Params  struct {
				Symbol, Tradedate, Cursor string
				Size                      int `json:"page_size"`
			}
		}
		if r.Method != "POST" || r.URL.String() != "https://hist.meoz.cn:6688/api" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Key != "synthetic" || req.Product != "level2_trade_history" || req.Params.Tradedate != "20240102" || req.Params.Symbol != "000001.SZ" || req.Params.Size != 2 || (calls == 0 && req.Params.Cursor != "") || (calls > 0 && req.Params.Cursor != "private-page-token") || calls >= len(replies) {
			t.Fatal("超出授权范围或未按页承接")
		}
		body := replies[calls]
		calls++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, e := meoz.NewHistoryClient(meoz.HistoryConfig{Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: "synthetic"}, nil), Products: []meoz.Product{meoz.Level2Trades}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if e != nil {
		t.Fatal(e)
	}
	q := meoz.Level2Query{StockDayQuery: meoz.StockDayQuery{ID: levelID, Day: "2024-01-02"}, PageSize: 2, MaxPages: maxPages}
	bad := q
	bad.ID.Venue = model.VenueBJSE
	if _, err := gc.Query(t.Context(), c, meoz.Level2TradeEndpoint(), historySelection, bad); err == nil || calls != 0 {
		t.Fatal("未拒绝代码错配")
	}
	r, err := gc.Query(t.Context(), c, meoz.Level2TradeEndpoint(), historySelection, q)
	if calls != len(replies) {
		t.Fatal(calls, err)
	}
	if strings.Contains(fmt.Sprint(r, err), "private-page-token") {
		t.Fatal("泄漏翻页令牌")
	}
	return r, err
}

func TestLevel2Trades(t *testing.T) {
	r, err := readLevel(t, 2, levelPage(true, printRow, cancelRow), levelPage(false, strings.Replace(printRow, `"B"`, `"S"`, 1)))
	if err != nil || len(r.Records) != 3 {
		t.Fatal(err, r)
	}
	first := r.Records[0].Value
	if first.Count != nil || first.Sequence != nil || first.Fields["trade_id"] != "9007199254740993" || first.Fields["bid_order_id"] != "0" || first.RawDirection != "B" || r.Records[1].Value.RawDirection != "" || !first.At.Time().Equal(r.Records[2].Value.At.Time()) || first.At.Time().Nanosecond() != 123000000 {
		t.Fatal("原字段丢失或同刻记录被合并")
	}
	n := 3
	start := first.At.Time().Truncate(time.Second)
	shares, _ := model.ParseDecimal("41")
	money, _ := model.ParseDecimal("490")
	s := stock.TradeSummary{ID: levelID, Day: first.Day, Times: model.TimeRange{Start: start, End: start.Add(time.Second)}, Basis: stock.Unadjusted, Status: stock.Final, Reference: "fixture-summary", Total: &n, Grain: stock.TradeGrain{Kind: stock.Tick}, Volume: model.Value{Unit: model.UnitShare, Number: &shares}, Amount: model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Number: &money}}
	codes := map[meoz.Level2Kind]bool{{TradeCode: "T"}: true, {TradeCode: "X", OrderCode: "C"}: false}
	v, err := meoz.CompareLevel2(r, s, codes, "synthetic-only")
	if err != nil || !v.Checked || v.Records != 2 || v.Expected != 3 || v.Excluded != 1 || v.Volume.Difference.String() != "-1" || v.Amount == nil || v.Amount.Difference.Sign() != 0 {
		t.Fatal(v, err)
	}
	early, _ := model.ParseInstant("2024-01-02T09:29:00+08:00")
	for _, change := range []func(*model.Provenance, *model.Provenance){
		func(batch, row *model.Provenance) { batch.Coverage.Market = "US" },
		func(batch, row *model.Provenance) { row.Source = "other" },
		func(batch, row *model.Provenance) { row.Collected = &early },
		func(batch, row *model.Provenance) {
			row.Coverage.Dates = &model.DateRange{Start: "2024-01-03", End: "2024-01-03"}
		},
		func(batch, row *model.Provenance) {
			row.Coverage.Times = &model.TimeRange{Start: start.Add(time.Hour), End: start.Add(2 * time.Hour)}
			row.Coverage.Dates = nil
		},
	} {
		wrong := r
		wrong.Records = append([]model.Record[stock.TradeDetail](nil), r.Records...)
		meta := *wrong.Records[0].Meta
		wrong.Records[0].Meta = &meta
		change(&wrong.Meta, &meta)
		if got, e := meoz.CompareLevel2(wrong, s, codes, "synthetic-only"); got.Checked || e == nil {
			t.Errorf("来源、时间或市场越界仍通过核对")
		}
	}
	delete(codes, meoz.Level2Kind{TradeCode: "X", OrderCode: "C"})
	if v, err := meoz.CompareLevel2(r, s, codes, "rules"); v.Checked || !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(v, err)
	}
}
func TestLevel2Gaps(t *testing.T) {
	for _, tc := range []struct {
		name     string
		pages, n int
		want     error
		bodies   []string
	}{
		{"budget", 1, 1, gc.ErrPageLimit, []string{levelPage(true, printRow)}},
		{"wrong day", 1, 0, model.ErrProtocol, []string{strings.Replace(levelPage(false, printRow), "20240102", "20240103", 1)}},
		{"foreign", 1, 1, model.ErrInvalidInstrumentID, []string{levelPage(false, printRow, strings.Replace(printRow, "000001", "000002", 1))}},
		{"not published", 1, 0, meoz.ErrNotReady, []string{`{"code":1002}`}},
		{"empty", 1, 0, model.ErrNotCovered, []string{levelPage(false)}},
		{"invalid clock", 1, 0, model.ErrInvalidTime, []string{levelPage(false, strings.Replace(printRow, "093000123", "093060123", 1))}},
		{"access stopped", 3, 1, model.ErrUnauthorized, []string{levelPage(true, printRow), `{"code":403}`}},
		{"quota", 2, 0, model.ErrRateLimited, []string{`{"code":429}`}},
		{"replayed page", 2, 2, gc.ErrRepeatedPage, []string{levelPage(true, printRow), levelPage(false, printRow)}},
		{"cursor", 3, 2, gc.ErrCursor, []string{levelPage(true, printRow), levelPage(true, cancelRow)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, e := readLevel(t, tc.pages, tc.bodies...)
			if !errors.Is(e, tc.want) || len(r.Records) != tc.n || tc.n > 0 && !errors.Is(e, model.ErrPartial) {
				t.Fatal(e, r)
			}
		})
	}
}
