package moneytree_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestSharedDailySnapshot(t *testing.T) {
	bj := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920001"}
	// 同一份合成截面：北市有量，深圳缺报，上海明确上报零。
	const lines = "920001.BJ,20251009,10,11,9,10,,,,1.42,1.420\n600003.SH,20251009,20,20,20,20,,,,0,0\n"
	r := providertest.NewRecorder(time.Time{}, issue("/daily_kline/date/20251009.csv"), csv(lines))
	cfg := moneytree.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{bj, sz, sh}, ByDate: true}
	c, err := moneytree.NewClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	q := func(id model.InstrumentID, day model.Date) stock.DailyRequest {
		return stock.DailyRequest{ID: id, Dates: model.DateRange{Start: day, End: day}, Expected: []model.Date{day}}
	}
	requests := []stock.DailyRequest{
		q(bj, "2025-09-30"), q(bj, "2025-10-09"), q(sz, "2025-10-09"), q(sh, "2025-10-09"),
	}
	out, err := stock.QueryDailyBatch(t.Context(), c, selection, requests)
	if !errors.Is(err, model.ErrPartial) || len(r.Calls()) != 2 || len(out) != 4 || !errors.Is(out[0].Err, model.ErrNotCovered) || !errors.Is(out[2].Err, stock.ErrMissingDay) {
		t.Fatalf("代码切换边界、缺报或截面复用错误 %v %v", out, err)
	}
	if len(out[1].Daily.Result.Records) != 1 || len(out[3].Daily.Result.Records) != 1 {
		t.Fatal("丢失有效记录")
	}
	a, b := out[1].Daily.Result.Records[0], out[3].Daily.Result.Records[0]
	if a.Value.ID != bj || a.Value.Status != stock.Provisional || a.Value.Volume.Normalized.Number.Cmp(model.DecimalFromInt(142)) != 0 ||
		a.Value.Amount.Source.Unit != model.UnitThousand || a.Value.Amount.Normalized.Number.Cmp(model.DecimalFromInt(1420)) != 0 ||
		b.Value.Volume.Normalized.Number.Sign() != 0 || a.Meta.Collected.String() != b.Meta.Collected.String() {
		t.Fatal("北市量额、采集版本或上海零成交错误")
	}
}
func TestBeijingCodeAndExplicitCNY(t *testing.T) {
	bj := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920001"}
	r := providertest.NewRecorder(time.Time{}, issue("/daily_kline/origin/920001.BJ.csv"), csv("920001.BJ,20251009,10,11,9,10,,,,1,1\n"))
	c, err := moneytree.NewClient(moneytree.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{bj}})
	if err != nil {
		t.Fatal(err)
	}
	q := stock.DailyRequest{ID: bj, Dates: model.DateRange{Start: "2025-10-09", End: "2025-10-09"}}
	q.ID.Code = "920002"
	if _, err := stock.QueryDaily(t.Context(), c, selection, q); !errors.Is(err, model.ErrUnsupported) || len(r.Calls()) != 0 {
		t.Fatalf("不能从候选代码推断币种 %v", err)
	}
	q.ID = bj
	out, err := stock.QueryDaily(t.Context(), c, selection, q)
	if err != nil || len(out.Result.Records) != 1 || out.Result.Records[0].Value.ID != bj {
		t.Fatalf("单股北市请求 %v", err)
	}
	bj.Code = "832000"
	if _, err := moneytree.NewClient(moneytree.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{bj}}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("接受未核实旧代码")
	}
}
