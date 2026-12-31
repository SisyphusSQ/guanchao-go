package flow

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type blockKey struct {
	BlockDay
	tradeID, evidence string
}

// 同页或异页的一条披露若同时带有成交号与原始位置，便能核对另两条
// 各自只带一个标识的记录。先连接所有可见标识，避免受页面到达顺序影响。
func groupBlocks(rows []model.Record[BlockInput]) [][]model.Record[BlockInput] {
	links := make(map[blockKey]int)
	parent := make([]int, len(rows))
	root := func(i int) int {
		for i != parent[i] {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for i, r := range rows {
		b := r.Value
		parent[i] = i
		for _, key := range []blockKey{{BlockDay: b.day(), tradeID: b.TradeID}, {BlockDay: b.day(), evidence: b.Evidence}} {
			if key.tradeID == "" && key.evidence == "" {
				continue
			}
			if j, ok := links[key]; ok {
				parent[root(i)] = root(j)
			} else {
				links[key] = i
			}
		}
	}
	groups := make([][]model.Record[BlockInput], len(rows))
	for i, r := range rows {
		j := root(i)
		groups[j] = append(groups[j], r)
	}
	return groups
}

// 同一位置不能同时指向两个不同成交号。金额等实报字段也必须一致。
// 返回有成交号的原行作为代表，不拼造原始记录。
func blockRepresentative(group []model.Record[BlockInput]) int {
	best := 0
	for i, r := range group {
		if r.Value.TradeID != "" && (group[best].Value.TradeID == "" || r.Value.Evidence != "" && group[best].Value.Evidence == "") {
			best = i
		}
	}
	first := group[best].Value
	id := first.TradeID
	first.TradeID, first.Evidence = "", ""
	for i, r := range group {
		if i == best {
			continue
		}
		b := r.Value
		if b.TradeID != "" && b.TradeID != id {
			return -1
		}
		b.TradeID, b.Evidence = "", ""
		if !reflect.DeepEqual(first, b) {
			return -1
		}
	}
	return best
}

func compareBlock(a, b model.Record[BlockTrade]) int {
	x, y := a.Value.Raw, b.Value.Raw
	return cmp.Or(cmp.Compare(x.Date, y.Date), cmp.Compare(x.ID.Code, y.ID.Code), cmp.Compare(x.Currency, y.Currency),
		cmp.Compare(x.TradeID, y.TradeID), cmp.Compare(x.Evidence, y.Evidence))
}

// QueryBlocks 从同一场所一次取齐原始页，按公开时间、证券与日期筛选。
// 跨页只按可核实身份归并，不用价格、量额、营业部或来源页码推定同一成交。
// 每笔折溢价的计算状态见 Premium.Status，不可算时仍可读取原始成交。
func QueryBlocks(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q BlockQuery) (BlockReport, error) {
	if q.AsOf.IsZero() {
		return BlockReport{}, model.ErrInvalidRequest
	}
	raw, readErr := guanchao.Query(ctx, c, BlocksEndpoint(), sel, q.BlockRequest)
	out := BlockReport{AsOf: q.AsOf, Result: model.Result[BlockTrade]{Meta: raw.Meta,
		Completeness: raw.Completeness, Failures: slices.Clone(raw.Failures)}}
	if raw.Completeness != model.Complete && raw.Completeness != model.Partial {
		return out, readErr
	}
	if raw.Meta.Origin != model.OriginRaw {
		return BlockReport{}, model.ErrProtocol
	}
	for _, f := range raw.Failures {
		if f.Instrument != nil && q.ID != (model.InstrumentID{}) && q.ID != *f.Instrument {
			return BlockReport{}, model.ErrProtocol
		}
	}
	var visibleRows []model.Record[BlockInput]
	for _, r := range raw.Records {
		b := r.Value
		visible, err := b.Published.VisibleAt(q.AsOf)
		if err != nil {
			out.fail(nil, q.Dates, err)
		}
		if !visible {
			continue
		}
		if r.Meta == nil {
			r.Meta = &raw.Meta
		}
		if !q.matches(b) || b.ID.Validate() != nil || b.ID.Asset != model.AssetStock || b.Date.Validate() != nil ||
			r.Meta.Origin != model.OriginRaw || r.Meta.Coverage.Dates == nil || !r.Meta.Coverage.Dates.Contains(b.Date) {
			out.fail(nil, q.Dates, model.ErrProtocol)
			continue
		}
		if err := checkDisclosureDate(b.Published, b.Date); err != nil {
			out.Invalid = append(out.Invalid, r)
			out.fail(&b.ID, dayRange(b.Date), err)
			continue
		}
		if strings.TrimSpace(b.TradeID) != b.TradeID || strings.TrimSpace(b.Evidence) != b.Evidence {
			out.Invalid = append(out.Invalid, r)
			out.fail(&b.ID, dayRange(b.Date), model.ErrInvalidValue)
			continue
		}
		visibleRows = append(visibleRows, r)
	}
	for _, g := range groupBlocks(visibleRows) {
		if len(g) == 0 {
			continue
		}
		i := blockRepresentative(g)
		if i < 0 {
			var distinct []model.Record[BlockInput]
			for _, r := range g {
				if slices.ContainsFunc(distinct, func(old model.Record[BlockInput]) bool { return reflect.DeepEqual(old.Value, r.Value) }) {
					out.Duplicates = append(out.Duplicates, r)
				} else {
					distinct = append(distinct, r)
				}
			}
			out.Conflicts = append(out.Conflicts, distinct)
			out.fail(&g[0].Value.ID, dayRange(g[0].Value.Date), ErrBlockConflict)
			continue
		}
		r := g[i]
		b := r.Value
		out.Duplicates = append(out.Duplicates, g[:i]...)
		out.Duplicates = append(out.Duplicates, g[i+1:]...)
		trade, err := normalizeBlock(b)
		if err != nil {
			out.Invalid = append(out.Invalid, r)
			out.fail(&b.ID, dayRange(b.Date), err)
			continue
		}
		if b.TradeID == "" && b.Evidence == "" {
			out.fail(&b.ID, dayRange(b.Date), ErrBlockIdentity)
		}
		trade.Premium.Status = trade.Premium.calculate(b, number(trade.Price), q.Benchmarks[b.day()], q.AsOf)
		out.Result.Records = append(out.Result.Records, model.Record[BlockTrade]{Value: trade, Meta: r.Meta})
	}
	slices.SortStableFunc(out.Result.Records, compareBlock)
	out.summarize()
	if len(out.Result.Failures) > 0 {
		out.Result.Completeness = model.Partial
		if len(out.Result.Records) == 0 && raw.Completeness != model.Partial {
			out.Result.Completeness = model.Failed
		}
	}
	return out, errors.Join(readErr, out.Result.Err())
}

func (out *BlockReport) fail(id *model.InstrumentID, dates model.DateRange, err error) {
	kind := model.ErrData
	if errors.Is(err, model.ErrProtocol) {
		kind = model.ErrProtocol
	}
	f := model.Failure{Object: "block.trades", Instrument: id, Coverage: model.Coverage{Market: model.MarketCN, Dates: &dates}, Err: model.NewError(kind, err)}
	if f.Validate() != nil {
		f.Instrument = nil
	}
	out.Result.Failures = append(out.Result.Failures, f)
}

func (out *BlockReport) summarize() {
	// 先按日期、证券、币种排序，一个分组内的算术错误不污染其他分组。
	var current BlockTotal
	var failed bool
	for i, r := range out.Result.Records {
		b := r.Value.Raw
		if i == 0 || b.day() != current.BlockDay || b.Currency != current.Currency {
			if i > 0 && !failed {
				out.Totals = append(out.Totals, current)
			}
			current = BlockTotal{BlockDay: b.day(), Currency: b.Currency}
			failed = false
		}
		if !failed {
			if err := current.add(r.Value); err != nil {
				out.fail(&b.ID, dayRange(b.Date), err)
				failed = true
			}
		}
	}
	if len(out.Result.Records) > 0 && !failed {
		out.Totals = append(out.Totals, current)
	}
}
