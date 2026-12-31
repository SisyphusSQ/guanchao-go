package stock_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

type reportedSource func(model.InstrumentID, string) (guanchao.Page[stock.ReportedQuote], error)

func (f reportedSource) FetchPage(_ context.Context, id model.InstrumentID, cursor string) (guanchao.Page[stock.ReportedQuote], error) {
	return f(id, cursor)
}

func TestReportedBatchCanceledOrTruncated(t *testing.T) {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Code: "600000", Asset: model.AssetStock}
	second := id
	second.Code = "600001"
	sel := guanchao.Selection{Source: "fixture", Method: model.MethodCustom}
	meta := model.Provenance{Source: sel.Source, Method: sel.Method, Coverage: model.Coverage{Market: id.Market}, Origin: model.OriginRaw, Precision: model.PrecisionMillisecond}
	scope := guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"}
	for _, tc := range []struct {
		mode  string
		want  error
		calls int
	}{
		{"before", model.ErrCanceled, 0}, {"between", model.ErrCanceled, 1}, {"during", model.ErrCanceled, 2}, {"truncated", guanchao.ErrTruncated, 2}, {"total", guanchao.ErrTruncated, 2},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.mode == "before" {
				cancel()
			}
			calls := 0
			f := reportedSource(func(got model.InstrumentID, cursor string) (guanchao.Page[stock.ReportedQuote], error) {
				calls++
				if got != id {
					t.Fatal("停止后调用了后续标的")
				}
				var p guanchao.Page[stock.ReportedQuote]
				p.Result.Meta, p.Result.Completeness = meta, model.Complete
				p.Result.Records = []model.Record[stock.ReportedQuote]{{Value: stock.ReportedQuote{ID: id}}}
				if cursor == "" {
					if tc.mode == "between" {
						cancel()
					} else {
						p.Next = "next"
					}
				} else {
					switch tc.mode {
					case "during":
						cancel()
						return guanchao.Page[stock.ReportedQuote]{}, ctx.Err()
					case "total":
						n := 2
						p.Info.Total = &n // 两行相同，总数声称有两只不同证券。
					default:
						p.Result.Records = nil
						p.Info.More = true
					}
				}
				return p, nil
			})
			c := guanchao.NewClient()
			if err := guanchao.Register(c, stock.ReportedQuoteEndpoint(), sel.Source, sel.Method, []guanchao.Scope{scope}, f); err != nil {
				t.Fatal(err)
			}
			out, err := stock.QueryReportedBatch(ctx, c, sel, []model.InstrumentID{id, second, id})
			if !errors.Is(err, tc.want) || calls != tc.calls || len(out.Items) != 2 || !out.Items[1].Skipped || !errors.Is(out.Items[1].Err, tc.want) {
				t.Fatal(err, calls)
			}
			if tc.calls != 0 && (!errors.Is(err, model.ErrPartial) || out.Items[0].Quote == nil || out.Items[0].Skipped) {
				t.Fatal("已读记录丢失", err)
			}
		})
	}
}
