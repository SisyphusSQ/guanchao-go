package quantsonar_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

const orderDay = `{"symbol":"600000.SH","trade_date":"20250919","buy_sm_vol":52,"sell_sm_vol":54,"buy_sm_amount":1.25,"sell_sm_amount":1.375,"buy_md_vol":1,"sell_md_vol":0,"buy_md_amount":3,"sell_md_amount":0,"buy_lg_vol":3,"sell_lg_vol":4,"buy_lg_amount":5,"sell_lg_amount":6,"buy_elg_vol":7,"sell_elg_vol":8,"buy_elg_amount":10,"sell_elg_amount":11,"net_mf_amount":-2.00,"net_mf_vol":-2}`

func dayFlow(t *testing.T, body string) (model.Result[qs.MoneyFlow], error) {
	t.Helper()
	c := metricClient(t, qs.MoneyFlows, "/v1/flows/moneyflow", "trade_date", "20250919", "["+body+"]")
	return gc.Query(t.Context(), c, qs.MoneyFlowEndpoint(), selection, qs.MoneyFlowQuery{ID: requested.ID, TradeDate: "2025-09-19", ConfirmedCNY: true})
}

func TestMoneyFlow(t *testing.T) {
	r, err := dayFlow(t, orderDay)
	if err != nil || len(r.Records) != 1 || r.Meta.Collected == nil || len(r.Records[0].Value.Bands) != 4 {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	b := v.Bands[0]
	if b.Definition.Kind != flow.Estimate || b.Definition.Criteria != "" || b.Definition.Direction != "" || b.BuyAmount.Unit != model.UnitTenThousand || b.SellLots.Unit != model.UnitLot || v.NetAmount.Number.String() != "-2.00" || v.Bands[1].SellLots.Number.Sign() != 0 {
		t.Fatal(v)
	}
	net, err := b.BuyAmount.Number.Sub(*b.SellAmount.Number)
	if err != nil || net.String() != "-0.125" {
		t.Fatal(net, err)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestMoneyFlowBounds(t *testing.T) {
	for _, tc := range []struct {
		body string
		want error
		keep int
	}{
		{"", model.ErrNotCovered, 0},
		{orderDay + "," + orderDay, gc.ErrKeyConflict, 2},
		{orderDay + "," + strings.Replace(orderDay, ".SH", ".SZ", 1), model.ErrProtocol, 1},
		{strings.Replace(orderDay, "20250919", "20250920", 1), model.ErrProtocol, 0},
		{strings.Replace(orderDay, "1.25", "-1", 1), model.ErrData, 1},
	} {
		r, err := dayFlow(t, tc.body)
		if !errors.Is(err, tc.want) || len(r.Records) != tc.keep {
			t.Fatal(err, r)
		}
	}
	r, err := dayFlow(t, `{"symbol":"600000.SH","trade_date":"20250919","buy_sm_vol":null,"net_mf_amount":0}`)
	if !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
	b := r.Records[0].Value.Bands[0]
	if b.BuyLots.Missing != model.MissingEmpty || b.SellLots != nil || r.Records[0].Value.NetAmount.Number.Sign() != 0 {
		t.Fatal(b)
	}
}
