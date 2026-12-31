package flow_test

import (
	"errors"
	"testing"

	g "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestConnectDisclosureChanges(t *testing.T) {
	for _, channel := range []flow.Channel{flow.ShanghaiNorth, flow.ShenzhenNorth} {
		for _, day := range []model.Date{"2024-05-10", "2024-05-13", "2024-08-16", "2024-08-19"} {
			r, err := channel.Disclosure(day)
			if err != nil || r.IntradayTurnover != (day < "2024-05-13") || r.DailyBuySell != (day < "2024-08-19") || (r.HoldingFrequency == flow.Quarterly) != (day >= "2024-08-19") {
				t.Fatal(r, err)
			}
		}
	}
	for _, c := range []flow.Channel{flow.ShanghaiSouth, flow.ShenzhenSouth} {
		r, e := c.Disclosure("2024-08-19")
		if e != nil || !r.DailyBuySell || r.HoldingFrequency != flow.Daily || r.HoldingTradingDay != 0 || r.Venue != "XHKG" {
			t.Fatal(r, e)
		}
	}
	if _, e := flow.ShenzhenNorth.Disclosure("2016-12-02"); !errors.Is(e, flow.ErrConnectField) {
		t.Fatal(e)
	}
}

func TestConnectPrivateArchiveServer(t *testing.T) {
	v := flow.ConnectInput{ConnectSeries: flow.ConnectSeries{Channel: flow.ShanghaiNorth, Frequency: flow.Daily, Field: flow.ConnectTurnover, Kind: flow.Official}, Point: flow.FlowPoint{Date: "2024-08-19"}, Evidence: publicDay("2024-08-19"), Value: value(t, "54", model.UnitCurrency, model.CurrencyCNY)}
	s, e := flow.NewConnectSource(flowSelection.Source, 1, v)
	if e != nil {
		t.Fatal(e)
	}
	const env = g.Server | g.Scheduled
	c := g.NewClient(g.WithEnvironment(env))
	if e = s.RegisterFor(c, env); e != nil {
		t.Fatal(e)
	}
	r, e := flow.QueryConnect(t.Context(), c, flowSelection, connectQuery(v))
	if e != nil || len(r.Result.Records) != 1 || r.Result.Meta.Method != model.MethodCustom {
		t.Fatal(r, e)
	}
}
