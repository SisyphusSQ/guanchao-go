package stock_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func detail(t *testing.T) stock.TradeDetail {
	t.Helper()
	w := events(t).Window
	return stock.TradeDetail{ID: w.ID, Day: w.Day, Version: w.Version, At: moment(t, w.Day, "09:30"),
		Fields: map[string]string{"时间": "09:30:00", "第五档": "012.00", "性质": "B"}, RawDirection: "B"}
}

func TestTradeDetailsPreserveSourceRows(t *testing.T) {
	s := events(t)
	a, b := detail(t), detail(t)
	zero, count := uint64(0), uint64(3)
	amount := num(0, model.UnitCurrency, model.CurrencyCNY)
	lots := num(0, model.UnitLot, "")
	a.Count, a.Volume, a.Amount = &zero, &lots, &amount
	b.Count, b.Volume = &count, &lots
	b.Amount = &model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Missing: model.MissingPlaceholder}
	b.Fields["成交额"] = "--"
	price, volume := num(12, model.UnitCurrency, model.CurrencyCNY), num(2, model.UnitShare, "")
	last := detail(t)
	last.Price, last.Volume = &price, &volume
	last.RawDirection, last.Direction = "涨", stock.Uptick
	last.Fields["性质"] = "涨"
	src, err := stock.NewTradeDetailSource("synthetic", s, []stock.TradeDetail{a, b, b, last})
	if err != nil {
		t.Fatal(err)
	}
	c, sel := eventClient(t, src)
	*lots.Number, *a.Count, a.Fields["第五档"] = model.DecimalFromInt(10), 9, "改写"
	got, err := stock.QueryTradeDetails(t.Context(), c, sel, s.Window)
	if err != nil || got.Result.Completeness != model.Complete || len(got.Result.Records) != 4 {
		t.Fatal("无序号的同秒同值记录应逐行保留", err)
	}
	if got.CoverageVerified || got.SummaryChecked || got.Total != nil || got.Replays != 0 {
		t.Fatal("读完所有页不足以证明覆盖、独立汇总、唯一总数或重放")
	}
	if got.Missing.Sequence != 4 || got.Missing.Count != 1 || got.Missing.Grain != 4 ||
		got.Missing.Direction != 3 || got.Missing.Price != 3 || got.Missing.Volume != 0 || got.Missing.Amount != 3 {
		t.Fatal("缺失计数错误", got.Missing)
	}
	rows := got.Result.Records
	for _, row := range rows {
		if row.Meta.Source != sel.Source || row.Meta.Precision != s.Precision ||
			row.Value.Sequence != nil || row.Value.Grain.Kind != "" || row.Value.At != a.At {
			t.Fatal("原始时刻、来源或未知粒度失真")
		}
	}
	first := rows[0].Value
	if first.Fields["第五档"] != "012.00" || first.Direction != stock.DirectionUnknown || first.RawDirection != "B" ||
		first.Volume.Unit != model.UnitLot || first.Volume.Number.Sign() != 0 || first.Amount.Number.Sign() != 0 || *first.Count != 0 {
		t.Fatal("未保留额外列、未解释方向、零笔数或零量额")
	}
	if *rows[1].Value.Count != 3 || rows[1].Value.Amount.Missing != model.MissingPlaceholder ||
		rows[2].Value.Fields["成交额"] != "--" || rows[3].Value.Amount != nil || rows[3].Value.Count != nil {
		t.Fatal("有笔数的零量记录、未提供列和占位符应区分，不得计算缺额")
	}
	first.Fields["第五档"] = ""
	*first.Volume.Number = model.DecimalFromInt(99)
	page, err := guanchao.QueryPage(t.Context(), c, stock.TradeDetailEndpoint(), sel, s.Window, "")
	if err != nil || page.Result.Records[0].Value.Fields["第五档"] != "012.00" || page.Result.Records[0].Value.Volume.Number.Sign() != 0 {
		t.Fatal("结果反向修改了来源", err)
	}
	for _, kind := range []stock.TradeKind{stock.Tick, stock.Grouped} {
		q := stock.TradeRequest{EventWindow: s.Window, Grain: stock.TradeGrain{Kind: kind}}
		if _, err := stock.QueryTrades(t.Context(), c, sel, q); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal("明细来源不得声明严格分笔或逐笔能力", err)
		}
	}
}

func queryDetailProvider(t *testing.T, w stock.EventWindow, p guanchao.Provider[stock.EventWindow, stock.TradeDetail]) (stock.TradeDetailResult, error) {
	t.Helper()
	c := guanchao.NewClient()
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	scope := guanchao.Scope{Market: w.ID.Market, Venue: w.ID.Venue, Asset: w.ID.Asset, Granularity: "trade_detail"}
	if err := guanchao.Register(c, stock.TradeDetailEndpoint(), sel.Source, sel.Method, []guanchao.Scope{scope}, p); err != nil {
		t.Fatal(err)
	}
	return stock.QueryTradeDetails(t.Context(), c, sel, w)
}

func TestTradeDetailsReportedKeys(t *testing.T) {
	s := events(t)
	a, b := detail(t), detail(t)
	seq, zero := uint64(7), uint64(0)
	a.Sequence, b.Sequence = &seq, &zero
	src, err := stock.NewTradeDetailSource("synthetic", s, []stock.TradeDetail{a, b, b})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		total int
		want  error
	}{{2, nil}, {3, guanchao.ErrTruncated}, {1, model.ErrProtocol}} {
		got, err := queryDetailProvider(t, s.Window, countedEvents[stock.EventWindow, stock.TradeDetail]{src, tc.total})
		if !errors.Is(err, tc.want) || !errors.Is(got.Result.Err(), tc.want) || len(got.Result.Records) != 3 ||
			got.Total == nil || *got.Total != tc.total || got.Replays != 1 || got.Missing.Sequence != 0 ||
			*got.Result.Records[0].Value.Sequence != 7 || *got.Result.Records[1].Value.Sequence != 0 {
			t.Fatal("仅有来源依据的重放可用于核对总数，保留全部原行和顺序", tc.total, err)
		}
	}
	conflict := detail(t)
	conflict.Sequence = b.Sequence
	conflict.Fields["第五档"] = "12.1"
	src, err = stock.NewTradeDetailSource("synthetic", s, []stock.TradeDetail{b, conflict})
	if err != nil {
		t.Fatal(err)
	}
	c, sel := eventClient(t, src)
	got, err := stock.QueryTradeDetails(t.Context(), c, sel, s.Window)
	if !errors.Is(err, guanchao.ErrKeyConflict) || !errors.Is(err, model.ErrPartial) || len(got.Result.Records) != 2 {
		t.Fatal("同序号的原文冲突须显式报告并保留双方", err)
	}
}

type detailPage struct {
	page guanchao.Page[stock.TradeDetail]
	err  error
}

func (p detailPage) FetchPage(context.Context, stock.EventWindow, string) (guanchao.Page[stock.TradeDetail], error) {
	return p.page, p.err
}

func TestTradeDetailsPartialReads(t *testing.T) {
	s := events(t)
	a, other := detail(t), detail(t)
	other.ID.Code = "000002"
	if _, err := stock.NewTradeDetailSource("synthetic", s, []stock.TradeDetail{other}); !errors.Is(err, model.ErrInvalidInstrumentID) {
		t.Fatal("不接受混入其他证券的文件", err)
	}
	s.Gaps = []model.TimeRange{{Start: s.Window.Times.Start.Add(time.Hour), End: s.Window.Times.End}}
	src, err := stock.NewTradeDetailSource("synthetic", s, []stock.TradeDetail{a, a})
	if err != nil {
		t.Fatal(err)
	}
	c, sel := eventClient(t, src)
	got, err := stock.QueryTradeDetails(t.Context(), c, sel, s.Window)
	if !errors.Is(err, stock.ErrEventGap) || !errors.Is(err, model.ErrPartial) || len(got.Result.Records) != 2 {
		t.Fatal("已知缺口不可静默", err)
	}
	limited, _ := eventClient(t, src, guanchao.WithPageLimit(1))
	got, err = stock.QueryTradeDetails(t.Context(), limited, sel, s.Window)
	if !errors.Is(err, guanchao.ErrPageLimit) || !errors.Is(err, model.ErrPartial) || len(got.Result.Records) != 1 {
		t.Fatal("翻页中断须保留已读明细", err)
	}
	page, err := src.FetchPage(t.Context(), s.Window, "")
	if err != nil {
		t.Fatal(err)
	}
	page.Info.Truncated = true
	page.Result.Records = append(page.Result.Records, model.Record[stock.TradeDetail]{Value: other})
	got, err = queryDetailProvider(t, s.Window, detailPage{page, nil})
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrInvalidInstrumentID) ||
		got.Result.Completeness != model.Partial || len(got.Result.Records) != 1 || got.Result.Records[0].Value.ID != a.ID {
		t.Fatal("截断与跨标的错误须同时保留", err)
	}
	if _, err := queryDetailProvider(t, s.Window, detailPage{err: model.ErrRateLimited}); !errors.Is(err, model.ErrRateLimited) {
		t.Fatal("不能将源端失败当作空结果", err)
	}
}

func TestTradeDetailValidation(t *testing.T) {
	v := detail(t)
	if err := v.Validate(); err != nil {
		t.Fatal("允许只保留时刻、原始列和未知方向", err)
	}
	value := num(12, model.UnitShare, "")
	v.Price = &value
	if !errors.Is(v.Validate(), model.ErrUnitMismatch) {
		t.Fatal("价格不能用股数单位")
	}
	v.Price = nil
	v.Grain.Kind = stock.TimeSlice
	if !errors.Is(v.Validate(), stock.ErrTradeGrain) {
		t.Fatal("没有固定区间不得标记时间片")
	}
	v.Grain.Interval = 3 * time.Second
	if err := v.Validate(); err != nil {
		t.Fatal("实报时间片不强求笔数", err)
	}
	v.Day = "2012-01-02"
	if !errors.Is(v.Validate(), model.ErrInvalidTime) {
		t.Fatal("交易日和明细时刻不符")
	}
}
