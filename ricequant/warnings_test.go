package ricequant_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	rq "github.com/SisyphusSQ/guanchao-go/v2/ricequant"
)

func TestReportedWarningChanges(t *testing.T) {
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000020"}
	const req = `{"method":"get_special_treatment_info","order_book_ids":["000020.XSHE"],"market":"cn"}`
	const raw = `order_book_id,change_date,info_date,symbol,type,description
000020.XSHE,2026-02-03,2026-02-02,甲,从ST变为*ST,事项一
000020.XSHE,2026-02-03,2026-02-02,甲,ST,事项二
000020.XSHE,2026-05-07,2026-05-06,ST甲,撤消*ST并实行ST,仅事项一
000020.XSHE,2026-06-02,,甲,撤销ST,
000020.XSHG,2026-06-02,2026-06-01,甲,撤销ST,场所不符
000020.XSHE,2026-06-02,2026-02-29,甲,撤销ST,日期不符
`
	var trips int
	cfg := settings(t, rq.WarningChanges, req, 200, raw, &trips)
	c, err := rq.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	if gc.Check(c, rq.StatusEndpoint(), selection, query) == nil {
		t.Fatal("未授权退市状态")
	}
	r, err := gc.Query(t.Context(), c, rq.WarningEndpoint(), selection, id)
	for _, want := range []error{rq.ErrHistory, model.ErrInvalidTime, model.ErrInvalidInstrumentID, model.ErrPartial} {
		if !errors.Is(err, want) {
			t.Fatal(err, want)
		}
	}
	if trips != 1 || len(r.Records) != 4 || r.Meta.Coverage.Dates != nil || r.Records[0].Meta.Coverage.Dates.Start != "2026-02-03" {
		t.Fatal(r)
	}
	a, b, d := r.Records[0].Value, r.Records[2].Value, r.Records[3].Value
	if a.Informed != "2026-02-02" || a.Effective != "2026-02-03" || a.Name != "甲" || a.Type != "从ST变为*ST" || b.Type != "撤消*ST并实行ST" || b.Description != "仅事项一" || d.Informed != "" || d.Description != "" {
		t.Fatal(a, b, d)
	}
}
