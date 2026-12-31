package flow_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 香港的前一日全在业务日前。东京的同一日则包含上海前日的最后一小时。
// UTC 同一日覆盖上海业务日和次日，不能因为跨两个日期就拒绝。
func TestDisclosureDateBoardsAndBlocks(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		zone             string
		date             model.Date
		want             error
		trade, benchmark flow.PremiumStatus
	}{
		{"Asia/Hong_Kong", "2000-01-30", model.ErrInvalidTime, flow.PremiumInvalid, flow.BenchmarkWrongDate},
		{"Asia/Tokyo", "2000-01-31", model.ErrTimeUncertain, flow.TradeUnavailable, flow.BenchmarkTimeUnknown},
		{"UTC", "2000-01-31", nil, flow.PremiumReady, flow.PremiumReady},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			when := model.Publication{Day: tc.date, Zone: tc.zone}
			q, board := boards(t)
			board.Key.Kind, board.Key.Period.Start = flow.MultiDayBoard, "2000-01-28"
			board.Published = when
			leaders, err := flow.QueryLeaders(ctx, registered(t, series(board)), demo, q)
			if !errors.Is(err, tc.want) || (len(leaders.Totals) == 1) != (tc.want == nil) {
				t.Fatal("多日榜按截止日核对", leaders, err)
			}

			bq, b, ref := blocks(t)
			original := b.Published
			b.Published = when
			result, err := flow.QueryBlocks(ctx, blockClient(t, true, b), blockSelection, bq)
			if !errors.Is(err, tc.want) || (len(result.Totals) == 1) != (tc.want == nil) {
				t.Fatal("成交日期和统计金额", result, err)
			}
			if p := flow.CalculatePremium(b, ref, bq.AsOf); p.Status != tc.trade || (p.Rate != nil) != (tc.want == nil) {
				t.Fatal("独立折溢价的成交侧", p)
			}
			b.Published, ref.Quote.Published = original, when
			bq.Benchmarks[flow.BlockDay{ID: b.ID, Date: b.Date}] = ref
			if p := flow.CalculatePremium(b, ref, bq.AsOf); p.Status != tc.benchmark || (p.Rate != nil) != (tc.want == nil) {
				t.Fatal("独立折溢价的参照侧", p)
			}
			result, err = flow.QueryBlocks(ctx, blockClient(t, true, b), blockSelection, bq)
			if err != nil || len(result.Result.Records) != 1 || result.Result.Records[0].Value.Premium.Status != tc.benchmark {
				t.Fatal("参照不可用时保留原成交", result, err)
			}
		})
	}
}

func TestDisclosureDateMarginAndHolders(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		zone string
		want error
	}{
		{"Asia/Hong_Kong", model.ErrInvalidTime},
		{"UTC", model.ErrTimeUncertain},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			q, set := marginSample(t, model.VenueXSHE)
			set.Details[0].Published = model.Publication{Day: "2024-01-30", Zone: tc.zone}
			r, err := flow.QueryMargin(ctx, marginClient(t, set), marginSelection, q)
			if !errors.Is(err, tc.want) || len(r.Markets) != 1 || len(r.Markets[0].Details.Result.Records) != 0 || len(r.Markets[0].Official.Result.Records) != 1 {
				t.Fatal("有误的明细不能参与对账，保留正式总表", r, err)
			}
			hq, now, prev := holderReports(t, flow.HolderCounts)
			now.Published = model.Publication{Day: "2024-03-30", Zone: tc.zone}
			holders := holderClient(t, now, prev)
			h, err := flow.QueryHolderCounts(ctx, holders, holderSelection, hq)
			if !errors.Is(err, tc.want) || h.Current.Selected != nil || h.Current.Average != nil || h.CountDelta != nil {
				t.Fatal("无效或不确定的季报不能计算户均或环比", h, err)
			}
			hq.AsOf = time.Date(2024, 3, 29, 0, 0, 0, 0, time.UTC)
			h, err = flow.QueryHolderCounts(ctx, holders, holderSelection, hq)
			if err != nil || h.Current.Status != flow.HolderUnpublished || h.Current.Selected != nil {
				t.Fatal("未来记录不应使更早的查询报日期错误", h, err)
			}
		})
	}
}
