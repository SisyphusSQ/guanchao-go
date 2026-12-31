package meoz

import (
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Level2Kind 保留来源中相互独立的记录代码和委托代码，空串也是可能的原值。
type Level2Kind struct{ TradeCode, OrderCode string }

// Level2Comparison 只比较同窗已按独立规则分出的记录。数量与金额的差均为
// 记录之和减独立汇总，金额来自接口计算值。Checked 不证明全市场或全天覆盖。
type Level2Comparison struct {
	Classification, Reference   string
	Records, Excluded, Expected int
	Volume                      stock.TradeWindowDelta
	Amount                      *stock.TradeWindowDelta
	Checked                     bool
}

// CompareLevel2 以调用方独立核实的交易所、日期和数据版本规则筛选同窗记录。
// codes 中 true 为成交，false 为已明确的非成交。未解释的代码停止核对。
// 不以重复成交编号去重，条数不符时仍交付差异。缺少独立总数时不宣称已核。
func CompareLevel2(r model.Result[stock.TradeDetail], summary stock.TradeSummary, codes map[Level2Kind]bool, classification string) (Level2Comparison, error) {
	var out Level2Comparison
	if err := r.Err(); err != nil {
		return out, err
	}
	if len(r.Records) == 0 || summary.Total == nil {
		return out, model.ErrNotCovered
	}
	m := r.Meta
	if m.Source != Source || m.Method != model.MethodOnline || m.Origin != model.OriginRaw || m.Collected == nil || m.Coverage.Market != model.MarketCN || m.Coverage.Dates == nil || *m.Coverage.Dates != (model.DateRange{Start: summary.Day, End: summary.Day}) {
		return out, model.ErrInvalidResult
	}
	if summary.Times.Validate() != nil || strings.TrimSpace(summary.Reference) == "" || strings.TrimSpace(classification) == "" ||
		*summary.Total < 0 || summary.Basis != stock.Unadjusted || summary.Status != stock.Final || summary.Grain != (stock.TradeGrain{Kind: stock.Tick}) {
		return out, model.ErrInvalidRequest
	}
	if m.Collected.Time().Before(summary.Times.End) {
		return out, model.ErrNotCovered
	}
	start, err := model.DateAt(summary.Times.Start, "Asia/Shanghai")
	if err != nil || start != summary.Day {
		return out, model.ErrInvalidTime
	}
	end, err := model.DateAt(summary.Times.End.Add(-1), "Asia/Shanghai")
	if err != nil || end != summary.Day {
		return out, model.ErrInvalidTime
	}
	vol, amt := summary.Volume, summary.Amount
	if vol.Validate() != nil || vol.Unit != model.UnitShare || vol.Number == nil || vol.Number.Sign() < 0 || amt.Validate() != nil || amt.Unit != model.UnitCurrency || amt.Currency != model.CurrencyCNY || amt.Number != nil && amt.Number.Sign() < 0 {
		return out, model.ErrInvalidValue
	}
	out = Level2Comparison{Reference: summary.Reference, Classification: classification, Expected: *summary.Total, Volume: stock.TradeWindowDelta{Summary: *vol.Number}}
	if amt.Number != nil {
		out.Amount = &stock.TradeWindowDelta{Summary: *amt.Number}
	}
	for _, row := range r.Records {
		v := row.Value
		meta := row.Meta
		if meta == nil {
			meta = &m
		}
		c := meta.Coverage
		if meta.Source != m.Source || meta.Method != m.Method || meta.Origin != m.Origin || meta.Collected == nil || meta.Collected.Time().Before(v.At.Time()) || meta.Collected.Time().After(m.Collected.Time()) ||
			c.Market != m.Coverage.Market || v.ID.Market != c.Market || c.Dates != nil && !c.Dates.Contains(v.Day) || c.Times != nil && !c.Times.Contains(v.At.Time()) {
			return Level2Comparison{}, model.ErrInvalidResult
		}
		if v.ID != summary.ID || v.Day != summary.Day || v.Version != "meoz.level2_trade_history" || v.Validate() != nil || v.Volume == nil || v.Volume.Number == nil || v.Volume.Unit != model.UnitShare || v.Amount == nil || v.Amount.Currency != model.CurrencyCNY || v.Amount.Unit != model.UnitCurrency || v.Amount.Number == nil {
			return Level2Comparison{}, model.ErrInvalidResult
		}
		if !summary.Times.Contains(v.At.Time()) {
			continue
		}
		code, okCode := v.Fields["trade_code"]
		order, okOrder := v.Fields["order_code"]
		trade, known := codes[Level2Kind{code, order}]
		if !okCode || !okOrder || !known {
			return Level2Comparison{}, model.ErrNotCovered
		}
		if !trade {
			out.Excluded++
			continue
		}
		out.Records++
		out.Volume.Intraday, err = out.Volume.Intraday.Add(*v.Volume.Number)
		if err != nil {
			return Level2Comparison{}, err
		}
		if out.Amount != nil {
			out.Amount.Intraday, err = out.Amount.Intraday.Add(*v.Amount.Number)
			if err != nil {
				return Level2Comparison{}, err
			}
		}
	}
	if out.Records == 0 {
		return out, model.ErrNotCovered
	}
	out.Volume.Difference, err = out.Volume.Intraday.Sub(out.Volume.Summary)
	if err != nil {
		return Level2Comparison{}, err
	}
	if out.Amount != nil {
		out.Amount.Difference, err = out.Amount.Intraday.Sub(out.Amount.Summary)
		if err != nil {
			return Level2Comparison{}, err
		}
	}
	out.Checked = true
	return out, nil
}
