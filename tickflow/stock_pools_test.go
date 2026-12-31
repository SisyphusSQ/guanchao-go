package tickflow_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func TestStockPoolSelection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := providertest.NewRecorder(time.Now(), reply(`{"data":[
			{"id":"CN_Equity_SW2_350104","region":"CN","category":"equity","name":"同名","symbol_count":1},
			{"id":"CN_ETF","region":"CN","category":"etf","name":"基金","symbol_count":1},
			{"id":"CN_Equity_SW3_640301","region":"CN","category":"equity","name":"同名","symbol_count":0}
		]}`), reply(`{"data":{
			"CN_Equity_SW3_640301":{"id":"CN_Equity_SW3_640301","region":"CN","category":"equity","name":"同名","symbol_count":0,"symbols":[]},
			"CN_Equity_A":{"id":"CN_Equity_A","region":"CN","category":"equity","name":"全体","symbol_count":3,"symbols":["000008.SZ","600008.SH","920002.BJ"]},
			"CN_Equity_SW2_350104":{"id":"CN_Equity_SW2_350104","region":"CN","category":"equity","name":"同名","symbol_count":1,"symbols":["000008.SZ"]}
		}}`))
		ids := []string{"CN_Equity_SW2_350104", "CN_Equity_A", "CN_Equity_SW3_640301"}
		tr := transport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Scheme != "https" || r.URL.Host != "free-api.tickflow.org" || r.Header.Get("X-API-Key") != "" {
				t.Fatal("非匿名来源")
			}
			switch r.Method + " " + r.URL.RequestURI() {
			case "GET /v1/universes":
			case "POST /v1/universes/batch":
				var req struct{ IDs []string }
				if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&req) != nil || !slices.Equal(req.IDs, ids) {
					t.Fatal("批量请求范围不符")
				}
			default:
				t.Fatal("请求路径不符")
			}
			return rec.RoundTrip(r)
		})
		c, err := tickflow.NewStockPoolClient(security.StockListConfig{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range [][]string{nil, {"CN_ETF"}, {"CN_Equity_SW4_000008"}, {ids[0], ids[0]}} {
			if err := guanchao.Check(c, tickflow.StockPoolMembersEndpoint(), selected, bad); !errors.Is(err, model.ErrInvalidRequest) {
				t.Fatalf("不应发送 %v", bad)
			}
		}
		list, err := guanchao.Query(t.Context(), c, tickflow.StockPoolsEndpoint(), selected, struct{}{})
		if err != nil || len(list.Records) != 2 || list.Records[0].Value.Members != nil || list.Meta.Collected == nil || list.Meta.Precision != model.PrecisionUnknown {
			t.Fatal(list.Completeness, err)
		}
		out, err := guanchao.Query(t.Context(), c, tickflow.StockPoolMembersEndpoint(), selected, ids)
		if err != nil || len(out.Records) != 3 || len(rec.Calls()) != 2 {
			t.Fatal(out.Completeness, err)
		}
		a, b, z := out.Records[0].Value, out.Records[1].Value, out.Records[2].Value
		if a.ID != ids[0] || !slices.Contains(a.Members, sz) || b.ID != ids[1] || len(b.Members) != 3 || b.Members[1] != sh || b.Members[2].Venue != model.VenueBJSE || z.Members == nil || len(z.Members) != 0 {
			t.Fatal("目录、场所或空成员语义不符")
		}
	})
}

func TestStockPoolPartial(t *testing.T) {
	rec := providertest.NewRecorder(time.Now(), reply(`{"data":{
		"CN_Equity_A_Expired":{"id":"CN_Equity_A_Expired","region":"CN","category":"equity","name":"退市","symbol_count":4,"symbols":["600008.SH","000008.SZ","600008.SH"]},
		"CN_Equity_SW1_610000":{"id":"CN_Equity_SW1_620000","region":"CN","category":"equity","name":"错池","symbol_count":0,"symbols":[]}
	}}`))
	c, err := tickflow.NewStockPoolClient(security.StockListConfig{Transport: rec})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"CN_Equity_A", "CN_Equity_A_Expired", "CN_Equity_SW1_610000"}
	out, err := guanchao.Query(t.Context(), c, tickflow.StockPoolMembersEndpoint(), selected, ids)
	for _, kind := range []error{model.ErrPartial, model.ErrProtocol, guanchao.ErrKeyConflict, guanchao.ErrTruncated} {
		if !errors.Is(err, kind) {
			t.Fatalf("未报 %v，得到 %v", kind, err)
		}
	}
	if !slices.ContainsFunc(out.Failures, func(f model.Failure) bool { return f.Object == ids[0] && errors.Is(f.Err, model.ErrNotCovered) }) ||
		len(out.Records) != 1 || out.Records[0].Value.SymbolCount != 4 || !slices.Equal(out.Records[0].Value.Members, []model.InstrumentID{sz}) {
		t.Fatal("缺池、截断或重复处理不符")
	}
}
