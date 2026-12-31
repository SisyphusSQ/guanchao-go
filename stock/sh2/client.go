package sh2

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Config 绑定调用方核实的人民币 A 股、通道、时段和份额单位。
// Reference 为本地可追溯的依据编号。未证明完整覆盖时保留 ConfirmedCoverage=false。
// Times 和 Gaps 均为左闭右开，PageSize 是每页最大行数，须大于零。
type Config struct {
	Stream            Stream
	Times             model.TimeRange
	Gaps              []model.TimeRange
	PageSize          int
	Reference         string
	ConfirmedCoverage bool
	VolumeUnit        model.Unit
	SharesPerLot      int64
}

func (cfg Config) valid() bool {
	if strings.TrimSpace(cfg.Reference) == "" || cfg.Times.Validate() != nil || !cfg.Times.Start.Before(cfg.Times.End) || cfg.PageSize < 1 {
		return false
	}
	switch cfg.VolumeUnit {
	case "", model.UnitShare:
		return cfg.SharesPerLot == 0
	case model.UnitLot:
		return cfg.SharesPerLot > 0
	default:
		return false
	}
}

// Client 建立只读客户端和对应的版本窗口。按 stock.TradeDetailEndpoint 保留字段原文，
// 只有已核实成交量单位的序列才另注册 stock.TickEndpoint。每个客户端只查单证券单通道。
// 不生成连续编号依据，不从行数确认市场覆盖，也不提供联网方法。
func (f *File) Client(cfg Config, options ...guanchao.Option) (*guanchao.Client, stock.EventWindow, error) {
	var w stock.EventWindow
	if f == nil || !cfg.valid() {
		return nil, w, model.ErrInvalidRequest
	}
	src := f.records[cfg.Stream]
	if len(src) == 0 {
		return nil, w, model.ErrNotCovered
	}
	if !f.accepts(cfg.Times.Start) || !f.accepts(cfg.Times.End.Add(-time.Nanosecond)) {
		return nil, w, model.NewError(model.ErrInvalidRequest, stock.ErrTradeDayTerms)
	}
	// 同一表中不同通道的源序号可以相同，不能把它们折成一个序列。
	binding, err := json.Marshal([]any{f.digest, f.day, cfg})
	if err != nil {
		return nil, w, model.ErrInvalidRequest
	}
	hash := sha256.Sum256(binding)
	w = stock.EventWindow{ID: cfg.Stream.ID, Day: f.day, Times: cfg.Times, Version: fmt.Sprintf("%s-%d-%x", f.layout, cfg.Stream.Channel, hash[:12])}
	series := stock.EventSeries{Window: w, Gaps: cfg.Gaps, Precision: model.PrecisionUnknown, PageSize: cfg.PageSize, Collected: &f.collected}
	var lot *model.QuantitySpec
	if cfg.VolumeUnit == model.UnitLot {
		lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(cfg.SharesPerLot)}
	}
	grain := stock.TradeGrain{Kind: stock.Tick}
	var details []stock.TradeDetail
	var trades []stock.TradeInput
	for _, row := range src {
		d := row.detail
		if !cfg.Times.Contains(d.At.Time()) {
			continue
		}
		d.Version = w.Version
		if cfg.VolumeUnit != "" {
			d.Volume = &model.Value{Number: &row.quantity, Unit: cfg.VolumeUnit}
			e := stock.Event{ID: d.ID, Day: d.Day, At: d.At, Version: w.Version, Sequence: *d.Sequence, Basis: stock.Unadjusted}
			trades = append(trades, stock.TradeInput{Event: e, Grain: grain, Price: *d.Price, Volume: *d.Volume, Amount: d.Amount, Direction: d.Direction, Lot: lot})
		}
		details = append(details, d)
	}
	d, err := stock.NewTradeDetailSource(Source, series, details)
	if err != nil {
		return nil, w, err
	}
	state := f.state(cfg)
	c := guanchao.NewClient(options...)
	if err := register(c, stock.TradeDetailEndpoint(), "trade_detail", w, d, state); err != nil {
		return nil, w, err
	}
	if cfg.VolumeUnit != "" {
		t, err := stock.NewTradeSource(Source, series, grain, trades)
		if err != nil {
			return nil, w, err
		}
		if err := register(c, stock.TickEndpoint(), "tick", w, t, state); err != nil {
			return nil, w, err
		}
	}
	return c, w, nil
}

type condition struct {
	field string
	kind  model.ErrorKind
	cause error
	at    time.Time
}

func (f *File) state(cfg Config) []condition {
	var issues []condition
	if !cfg.ConfirmedCoverage {
		issues = append(issues, condition{field: "coverage", kind: model.ErrNotCovered, cause: ErrUnconfirmed})
	}
	if cfg.VolumeUnit == "" {
		issues = append(issues, condition{field: "quantity", kind: model.ErrNotCovered, cause: model.ErrUnitMismatch})
	}
	for _, v := range f.issues {
		if v.stream.ID.Code != "" && v.stream.ID != cfg.Stream.ID || v.stream.Channel != 0 && v.stream.Channel != cfg.Stream.Channel {
			continue
		}
		issues = append(issues, condition{field: fmt.Sprintf("row.%d.%s", v.Row, v.Field), kind: model.ErrData, cause: v.Issue, at: v.at})
	}
	return issues
}

// 复用成交序列的逐行克隆、窗口裁剪和分页规则，只在末页附加本文件的未核项。
func register[Q, T any](c *guanchao.Client, ep *guanchao.Endpoint[Q, T], granularity string, w stock.EventWindow, src *stock.EventSource[Q, T], issues []condition) error {
	scope := guanchao.Scope{Market: w.ID.Market, Venue: w.ID.Venue, Asset: w.ID.Asset, Granularity: granularity, Times: &w.Times}
	fetch := func(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
		page, err := src.FetchPage(ctx, q, cursor)
		if err != nil {
			return page, err
		}
		r := &page.Result
		r.Meta.Method = model.MethodFile
		if page.Next != "" || r.Completeness == model.NotCovered {
			return page, nil
		}
		for _, v := range issues {
			if len(r.Records) == 0 && v.field == "quantity" {
				continue
			}
			coverage := r.Meta.Coverage
			if !v.at.IsZero() {
				if !coverage.Times.Contains(v.at) {
					continue
				}
				coverage.Times = &model.TimeRange{Start: v.at, End: v.at.Add(time.Nanosecond)}
			}
			id := w.ID
			r.Failures = append(r.Failures, model.Failure{Instrument: &id, Object: v.field, Coverage: coverage, Err: model.NewError(v.kind, v.cause)})
		}
		if len(r.Failures) > 0 {
			r.Completeness = model.Partial
		}
		return page, nil
	}
	return guanchao.RegisterFor(c, ep, Source, model.MethodFile, []guanchao.Scope{scope}, builtin.Bind(Source, model.MethodFile, fetch), guanchao.Local|guanchao.Offline)
}
