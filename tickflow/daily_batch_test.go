package tickflow_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/providertest"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/tickflow"
)

func TestServerDailyOnly(t *testing.T) {
	r := providertest.NewRecorder(time.Time{}, reply(rows))
	c, err := tickflow.NewClient(tickflow.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{sz}},
		guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(c, stock.BarEndpoint(), selected, period(t, sz, stock.Week, "2024-01-07")); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("后台日线不可外推至周线 %v", err)
	}
	early := daily
	early.Dates = model.DateRange{Start: "2023-12-29", End: "2023-12-29"}
	other := daily
	other.ID.Venue, other.ID.Code = model.VenueBJSE, "920001"
	items, err := stock.QueryDailyBatch(t.Context(), c, selected, []stock.DailyRequest{early, other, daily})
	if !errors.Is(err, model.ErrPartial) || !errors.Is(items[0].Err, model.ErrNotCovered) || !errors.Is(items[1].Err, model.ErrUnsupported) ||
		items[2].Err != nil || len(items[2].Daily.Result.Records) != 2 || len(r.Calls()) != 1 {
		t.Fatalf("错误的权限或日期边界 %v %v", items, err)
	}
}

func TestDailyCoverageEvidence(t *testing.T) {
	const keyed = `{"data":{"000008.SZ":{"timestamp":[],"open":[],"high":[],"low":[],"close":[],"volume":[],"amount":[]}}}`
	for _, tc := range []struct {
		name, body string
		want       model.Completeness
		cause      error
	}{
		{"未报证券", `{"data":{}}`, model.NotCovered, model.ErrNotCovered},
		{"缺少主体", `{"data":null}`, model.Failed, model.ErrProtocol},
		{"同证券完整空列", keyed, model.Complete, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := setup(providertest.NewRecorder(time.Time{}, reply(tc.body)))
			if err != nil {
				t.Fatal(err)
			}
			q := daily
			q.Expected = []model.Date{}
			out, err := stock.QueryDaily(t.Context(), c, selected, q)
			if !errors.Is(err, tc.cause) || out.Result.Completeness != tc.want || out.Result.Empty() != (tc.want == model.Complete) {
				t.Fatalf("覆盖状态 %s %v", out.Result.Completeness, err)
			}
		})
	}
}

func TestDailyReachedCount(t *testing.T) {
	// 一个自然日返回两行，第二行坏值不应抹掉第一行或掩盖已触顶的事实。
	body := strings.NewReplacer("1704211200000", "1704124800000", "3.12e3", "null").Replace(rows)
	c, err := setup(providertest.NewRecorder(time.Time{}, reply(body)))
	if err != nil {
		t.Fatal(err)
	}
	q := daily
	q.Dates.End = q.Dates.Start
	out, err := stock.QueryDaily(t.Context(), c, selected, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, guanchao.ErrTruncated) ||
		!errors.Is(err, stock.ErrSourceLimit) || !errors.Is(err, stock.ErrInvalidDailyRow) ||
		len(out.Result.Records) != 1 || out.Result.Records[0].Value.MaxRows != 2 {
		t.Fatalf("触顶和坏行都须保留，记录 %d，失败 %v", len(out.Result.Records), err)
	}
}
