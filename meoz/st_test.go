package meoz_test

import (
	"errors"
	"net/http"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestSTDoesNotInferFromName(t *testing.T) {
	q := meoz.StockDayQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600696"}, Day: "2026-03-12"}
	const rows = `{"code":200,"data":{"fields":["tradedate","symbol","name","type","type_name"],"items":[
	["20260312","600696","*ST甲","ST","特别处理"],
	["20260312","600696","甲","*ST","退市风险警示"],
	["20260312","600696","ST甲",null,null],
	["20260312","600695","ST乙","ST","特别处理"],
	["20260313","600696","ST甲","ST","特别处理"],
	["20260312","600696","甲","X",null]
]}}`
	p := stockReply{meoz.Shenzhen, meoz.STFlags, `{"symbols":"600696","enddate":"20260312"}`, "tradedate,symbol,name,type,type_name", 200, rows}
	c := p.client(t)
	if gc.Check(c, meoz.NameChangeEndpoint(), historySelection, nameQuery()) == nil {
		t.Fatal("未授权的名称段产品")
	}
	r, err := gc.Query(t.Context(), c, meoz.STEndpoint(), historySelection, q)
	for _, want := range []error{meoz.ErrStockHistory, model.ErrInvalidInstrumentID, model.ErrInvalidTime, model.ErrProtocol} {
		if !errors.Is(err, want) {
			t.Fatal(r, err, want)
		}
	}
	if len(r.Records) != 3 || r.Completeness != model.Partial || *r.Records[0].Value.Type != "ST" || *r.Records[1].Value.Type != "*ST" || r.Records[2].Value.Type != nil {
		t.Fatal(r, err)
	}
	for _, rec := range r.Records {
		if rec.Value.ID != q.ID || rec.Meta == nil || rec.Meta.Collected == nil || rec.Meta.Source != meoz.Source || rec.Meta.Method != model.MethodOnline || rec.Meta.Coverage.Dates.Start != q.Day {
			t.Fatal(rec)
		}
	}
}

func TestStockDayCodeChanges(t *testing.T) {
	tr := historyTransport(func(*http.Request) (*http.Response, error) { t.Fatal("仅离线"); return nil, nil })
	c, err := meoz.NewIntradayClient(meoz.IntradayConfig{Transport: tr, Center: meoz.Shanghai, Products: []meoz.Product{meoz.STFlags}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code              string
		day               model.Date
		original, allowed bool
	}{
		{"000001", "2025-10-09", false, false},
		{"832317", "2021-11-14", false, false}, {"832317", "2021-11-15", false, true},
		{"832317", "2025-10-09", false, false}, {"920002", "2025-10-08", false, false},
		{"920002", "2025-10-09", false, true},
		{"920128", "2024-05-29", true, false}, {"920128", "2024-05-30", true, true},
	} {
		q := meoz.StockDayQuery{ID: model.InstrumentID{Market: "CN", Venue: "BJSE", Asset: "stock", Code: tc.code}, Day: tc.day, Original920: tc.original}
		if e := gc.Check(c, meoz.STEndpoint(), historySelection, q); (e == nil) != tc.allowed {
			t.Fatal(tc, e)
		}
	}
}
