package stock

import (
	"context"
	"errors"
	"maps"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// TradeDetail 是来源披露的一行分笔明细。Fields 保留原始列名和文本，包括未解释的列。
// Sequence 只填来源明确的唯一行序号。Count 是实报笔数，两者 nil 表示未提供，允许实报零。
// Grain 零值表示粒度未知，不由笔数或相邻时刻推断。RawDirection 保留未解释的方向原文。
// 价量额沿用来源单位，nil 表示没有映射该字段，已映射的空值由 model.Value.Missing 标记。
type TradeDetail struct {
	ID                    model.InstrumentID
	Day                   model.Date
	Version               string
	At                    model.Instant
	Sequence, Count       *uint64
	Grain                 TradeGrain
	Direction             Direction
	RawDirection          string
	Price, Volume, Amount *model.Value
	Fields                map[string]string
}

// TradeDetailMissing 逐项统计返回明细中缺失或无法确认的行数。实报零不计入缺失。
// Direction 统计无法解释方向的行，原文仍可能存在。
type TradeDetailMissing struct {
	Sequence, Count, Grain, Direction int
	Price, Volume, Amount             int
}

// TradeDetailResult 保留原顺序及所有可读行，含重放和冲突。Total 仅为分页来源声明的
// 唯一记录总数。Replays 只统计有源序号且同值的重放。Result.Completeness 仅描述读取结果。
// 本查询不证明市场范围完整，也不核对独立汇总，CoverageVerified 和 SummaryChecked 均为 false。
// 需要严格核对时，须另备满足 QueryTrades 与 CompareTradeWindow 要求的证据。
type TradeDetailResult struct {
	Window           EventWindow
	Result           model.Result[TradeDetail]
	Missing          TradeDetailMissing
	Total            *int
	Replays          int
	CoverageVerified bool
	SummaryChecked   bool
}

// Validate 检查单行的证券、上海自然日、版本和已映射字段，允许来源未提供可选字段。
func (d TradeDetail) Validate() error {
	if d.ID.Validate() != nil || d.ID.Asset != model.AssetStock || !cnVenue(d.ID.Venue) {
		return model.ErrInvalidInstrumentID
	}
	if !versionName.MatchString(d.Version) {
		return model.ErrInvalidValue
	}
	if day, err := model.DateAt(d.At.Time(), "Asia/Shanghai"); err != nil || d.At.String() == "" || day != d.Day {
		return model.ErrInvalidTime
	}
	return d.validateFields()
}

func (d TradeDetail) validateFields() error {
	if d.Grain != (TradeGrain{}) && !d.Grain.valid() {
		return ErrTradeGrain
	}
	if d.Count != nil && (d.Grain.Kind == Tick && *d.Count != 1 || d.Grain.Kind == Grouped && *d.Count < 2) {
		return ErrTradeGrain
	}
	if !d.Direction.valid() {
		return model.ErrInvalidValue
	}
	for _, value := range []*model.Value{d.Price, d.Volume, d.Amount} {
		if value == nil {
			continue
		}
		if err := value.Validate(); err != nil {
			return err
		}
		if value.Number != nil && value.Number.Sign() < 0 {
			return model.ErrInvalidValue
		}
	}
	if d.Volume != nil && d.Volume.Unit != model.UnitShare && d.Volume.Unit != model.UnitTenThousandShares && d.Volume.Unit != model.UnitLot {
		return model.ErrUnitMismatch
	}
	if d.Price != nil && d.Price.Currency == "" || d.Amount != nil && d.Amount.Currency == "" {
		return model.ErrUnitMismatch
	}
	if d.Price != nil && d.Amount != nil && d.Price.Currency != d.Amount.Currency {
		return model.ErrInvalidCurrency
	}
	return nil
}

func (d TradeDetail) stamp() Event {
	e := Event{ID: d.ID, Day: d.Day, Version: d.Version, At: d.At}
	if d.Sequence != nil {
		e.Sequence = *d.Sequence
	}
	return e
}

func (d TradeDetail) clone() TradeDetail {
	d.Sequence, d.Count = copyOf(d.Sequence), copyOf(d.Count)
	d.Price, d.Volume, d.Amount = cloneAmount(d.Price), cloneAmount(d.Volume), cloneAmount(d.Amount)
	d.Fields = maps.Clone(d.Fields)
	return d
}

func (m *TradeDetailMissing) observe(d TradeDetail) {
	if d.Sequence == nil {
		m.Sequence++
	}
	if d.Count == nil {
		m.Count++
	}
	if d.Grain.Kind == "" {
		m.Grain++
	}
	if d.Direction == DirectionUnknown {
		m.Direction++
	}
	if d.Price == nil || d.Price.Number == nil {
		m.Price++
	}
	if d.Volume == nil || d.Volume.Number == nil {
		m.Volume++
	}
	if d.Amount == nil || d.Amount.Number == nil {
		m.Amount++
	}
}

const tradeDetailGranularity = "trade_detail"

var tradeDetails = guanchao.NewEndpoint[EventWindow, TradeDetail]("stock.trade_details", func(w EventWindow) (guanchao.Scope, error) {
	return w.scope(tradeDetailGranularity)
})

// TradeDetailEndpoint 返回按来源字段读取的独立端点，不能用于声明逐笔或严格分笔能力。
func TradeDetailEndpoint() *guanchao.Endpoint[EventWindow, TradeDetail] {
	ep := *tradeDetails
	return &ep
}

// NewTradeDetailSource 复制自备分笔明细，按来源位置分页，注册方式为 model.MethodCustom。
// series.Window 仅限定可查询范围，不能证明范围内的成交齐全。
func NewTradeDetailSource(name string, series EventSeries, rows []TradeDetail) (*EventSource[EventWindow, TradeDetail], error) {
	s := &EventSource[EventWindow, TradeDetail]{
		endpoint: TradeDetailEndpoint(), stamp: TradeDetail.stamp, clone: TradeDetail.clone,
		request: func(w EventWindow) (EventWindow, error) {
			_, err := w.scope(tradeDetailGranularity)
			return w, err
		},
	}
	return s.load(name, series, rows, tradeDetailGranularity, series.Window.checkStamp)
}

// QueryTradeDetails 按来源顺序读取业务时刻落入窗口的明细。未提供源序号时，
// 同秒同值也全部保留。已知缺口、分页中断或同序号冲突与可读行一起返回。
func QueryTradeDetails(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, w EventWindow) (TradeDetailResult, error) {
	raw, total, readErr := guanchao.QueryWithTotal(ctx, c, TradeDetailEndpoint(), sel, w)
	batch, err := eventBatch[TradeDetail](w, raw)
	if err != nil {
		return TradeDetailResult{}, errors.Join(err, readErr)
	}
	out := TradeDetailResult{Window: w, Total: total, Result: batch}
	r := &out.Result
	if raw.Completeness != model.Complete && raw.Completeness != model.Partial {
		return out, readErr
	}
	groups := make(map[uint64][]model.Record[TradeDetail])
	for _, row := range raw.Records {
		d := row.Value
		e := d.stamp()
		if cause := w.checkStamp(e); cause != nil {
			r.Failures = append(r.Failures, eventFailure(w, e.Sequence, "identity", cause))
			continue
		}
		meta, ok := eventMeta(raw.Meta, row, d.At.Time())
		if !ok {
			r.Failures = append(r.Failures, eventFailure(w, e.Sequence, "provenance", model.ErrProtocol))
			continue
		}
		if cause := d.validateFields(); cause != nil {
			r.Failures = append(r.Failures, eventFailure(w, e.Sequence, "detail", cause))
			continue
		}
		if d.Direction == "" {
			d.Direction = DirectionUnknown
		}
		out.Missing.observe(d)
		record := model.Record[TradeDetail]{Value: d, Meta: &meta}
		r.Records = append(r.Records, record)
		if d.Sequence == nil {
			continue
		}
		n := *d.Sequence
		if !addEvent(groups, n, record) {
			out.Replays++
		} else if len(groups[n]) == 2 {
			r.Failures = append(r.Failures, eventFailure(w, n, "conflict", guanchao.ErrKeyConflict))
		}
	}
	// 缺号的行可能独立，也可能重放，不能用它们证明已取齐。仅报告必然不符的总数。
	if total != nil && len(r.Records) == len(raw.Records) {
		switch {
		case len(groups)+out.Missing.Sequence < *total:
			r.Failures = append(r.Failures, eventFailure(w, 0, "total", guanchao.ErrTruncated))
		case len(groups) > *total || *total == 0 && len(r.Records) != 0:
			r.Failures = append(r.Failures, eventFailure(w, 0, "total", model.ErrProtocol))
		}
	}
	err = finishEventBatch(r, len(raw.Failures), readErr)
	return out, err
}
