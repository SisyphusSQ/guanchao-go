package stock_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestSplitDailyAndQueryBatch(t *testing.T) {
	q := request()
	q.Order = stock.Descending
	// 2 月 1 日已另据全天停牌通知和来源口径排除。末日确实上报零，首日缺报。
	q.Expected = []model.Date{q.Dates.End, q.Dates.Start}
	parts, err := stock.SplitDaily(q, "2000-02-01", "2000-02-02")
	if err != nil || len(parts) != 3 || parts[1].Expected == nil || len(parts[1].Expected) != 0 {
		t.Fatalf("分段丢掉明确空集 %v %v", parts, err)
	}
	for i, want := range []model.Date{q.Dates.End, "2000-02-01", q.Dates.Start} {
		if parts[i].Dates.Start != want || parts[i].Dates.End != want || parts[i].Order != q.Order {
			t.Fatalf("分段错位 %v", parts[i])
		}
	}
	value := row(q.Dates.End)
	value.Status = stock.Provisional
	value.Volume = num(0, model.UnitShare, "")
	value.Amount = num(0, model.UnitCurrency, model.CurrencyCNY)
	source, err := stock.NewDailySource("archive", stock.DailySeries{ID: q.ID, Dates: q.Dates, Rows: []stock.DailyInput{value}})
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err := source.Register(c); err != nil {
		t.Fatal(err)
	}
	missing := q
	missing.ID.Code = "000002"
	inputs := []stock.DailyRequest{parts[0], missing, parts[1], parts[2]}
	items, err := stock.QueryDailyBatch(t.Context(), c, guanchao.Selection{Source: "archive", Method: model.MethodCustom}, inputs)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, stock.ErrMissingDay) || len(items) != len(inputs) {
		t.Fatalf("未保留批次内的局部失败 %v %v", items, err)
	}
	if items[0].Err != nil || len(items[0].Daily.Result.Records) != 1 {
		t.Fatalf("零成交缺失 %v", items[0])
	}
	bar := items[0].Daily.Result.Records[0].Value
	if bar.Status != stock.Provisional || bar.Volume.Normalized.Number.Sign() != 0 {
		t.Fatal("零成交或定稿状态失真")
	}
	if !errors.Is(items[1].Err, model.ErrNotCovered) || items[1].Request.ID != missing.ID || items[1].Daily.Result.Empty() {
		t.Fatal("未覆盖证券被误报为空集")
	}
	if items[2].Err != nil || !items[2].Daily.ExpectedChecked || !items[2].Daily.Result.Empty() {
		t.Fatal("停牌日不应补行或误报缺日")
	}
	if !slices.Equal(items[3].Daily.Gaps, []model.Date{q.Dates.Start}) || items[3].Daily.Result.Empty() {
		t.Fatal("缺报不能认作全天停牌")
	}
}

func TestSplitDailyBounds(t *testing.T) {
	q := request()
	got, err := stock.SplitDaily(q, q.Dates.End)
	if err != nil || got[0].Expected != nil || got[0].Dates.End != "2000-02-01" || got[1].Expected != nil {
		t.Fatalf("边界或未核日历语义丢失 %v %v", got, err)
	}
	for _, cuts := range [][]model.Date{{q.Dates.Start}, {"2000-02-03"}, {"2000-01-32"}, {q.Dates.End, q.Dates.End}, {q.Dates.End, "2000-02-01"}} {
		if _, err := stock.SplitDaily(q, cuts...); !errors.Is(err, model.ErrInvalidRequest) {
			t.Errorf("接受无效分段 %v %v", cuts, err)
		}
	}
}

func TestDailyBatchStopsOnDeniedPage(t *testing.T) {
	q := request()
	for _, cause := range []error{model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota, context.Canceled} {
		t.Run(cause.Error(), func(t *testing.T) {
			calls := 0
			c, sel := client(t, func(_ context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
				calls++
				if cursor != "" {
					return guanchao.Page[stock.DailyInput]{}, cause
				}
				p := page(q, row(q.Dates.Start))
				p.Next = "private"
				return p, nil
			})
			out, err := stock.QueryDailyBatch(t.Context(), c, sel, []stock.DailyRequest{q, q})
			if calls != 2 || len(out) != 2 || !errors.Is(err, cause) || !errors.Is(err, model.ErrPartial) || len(out[0].Daily.Result.Records) != 1 {
				t.Fatalf("中断后错误地继续发送或丢失已读行 %d %v %v", calls, out, err)
			}
			if !out[1].Skipped || out[1].Err == nil || out[1].Daily.Result.Empty() || errors.Is(out[1].Err, model.ErrPartial) {
				t.Fatalf("后续未发送项状态错误 %v", out[1])
			}
			if strings.Contains(fmt.Sprintf("%#v %v", out[0], out[0]), q.ID.Code) {
				t.Fatal("不应展开私有请求和行情")
			}
		})
	}
}

func TestDailyBatchKeepsDenialOnWrongID(t *testing.T) {
	for _, other := range []model.InstrumentID{
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000002"},
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"},
	} {
		t.Run(string(other.Venue), func(t *testing.T) {
			q := request()
			calls := 0
			c, sel := client(t, func(_ context.Context, q stock.DailyRequest, _ string) (guanchao.Page[stock.DailyInput], error) {
				calls++
				p := page(q)
				p.Result.Completeness = model.Failed
				p.Result.Failures = []model.Failure{{
					Instrument: &other, Coverage: p.Result.Meta.Coverage, Err: model.NewError(model.ErrUnauthorized, nil),
				}}
				return p, nil
			})
			items, err := stock.QueryDailyBatch(t.Context(), c, sel, []stock.DailyRequest{q, q})
			if calls != 1 || !items[1].Skipped || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrUnauthorized) {
				t.Fatalf("错误的证券身份不能掩盖拒权 %d %v %v", calls, items, err)
			}
		})
	}
}
