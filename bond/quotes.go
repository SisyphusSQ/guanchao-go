package bond

import (
	"context"
	"errors"
	"fmt"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// CloseState 是来源对该交易日的说明，不能根据有无价格反推停牌。
type CloseState string

const (
	ReportedClose    CloseState = "reported"
	HaltedClose      CloseState = "halted"
	MissingClose     CloseState = "missing"
	PreliminaryClose CloseState = "preliminary"
)

// Closing 表示一条收盘记录，Date 为 Zone 下的交易日。Price 仅接受货币主单位或其百分之一。
// 停牌日来源若仍列示参考数值，保留原值但不当作当日收盘。
type Closing struct {
	Date      model.Date
	Zone      string
	State     CloseState
	Price     *model.Value
	Published model.Publication
	Revised   *model.Publication
	Version   string
	Reference string
}

func (p Closing) edition() Edition {
	return Edition{Effective: p.Date, Published: p.Published, Revised: p.Revised, Version: p.Version, Reference: p.Reference}
}

func (p Closing) clone() Closing {
	e := p.edition().clone()
	p.Published, p.Revised = e.Published, e.Revised
	if p.Price != nil {
		p.Price = clone(p.Price)
		p.Price.Number = clone(p.Price.Number)
	}
	return p
}

func (p Closing) validate() error {
	if err := p.edition().validate(); err != nil {
		return err
	}
	dates, err := p.Published.DatesIn(p.Zone)
	if err != nil {
		return err
	}
	if dates.End < p.Date {
		return model.ErrInvalidTime
	}
	if dates.Start < p.Date {
		return model.ErrTimeUncertain
	}
	if p.Price != nil {
		if err := p.Price.Validate(); err != nil {
			return err
		}
		if p.Price.Unit != model.UnitCurrency && p.Price.Unit != model.UnitCent {
			return model.ErrInvalidUnit
		}
		if p.Price.Number != nil && p.Price.Number.Sign() < 0 {
			return model.ErrInvalidValue
		}
	}
	switch p.State {
	case ReportedClose:
		if p.Price == nil || p.Price.Number == nil {
			return model.ErrInvalidValue
		}
	case MissingClose:
		if p.Price != nil && p.Price.Number != nil {
			return model.ErrInvalidValue
		}
	case HaltedClose, PreliminaryClose:
	default:
		return model.ErrData
	}
	return nil
}

// ConvertibleQuote 按本次发行和报价面值保留净价或全价，Face 与每张面值可以不同。
type ConvertibleQuote struct {
	Key
	Closing
	Kind PriceKind
	Face model.Decimal
}

// ShareQuote 保留正股当日每股原报价及复权口径。复权值可留档但不用于转股计算。
type ShareQuote struct {
	ID model.InstrumentID
	Closing
	Basis stock.PriceBasis
}

// ShareFromDaily 将一个已归一化日线的来源价格接入本地档案。须另给可见时点、
// 时区、版本、停牌依据与引用，不从成交量猜测是否停牌。
func ShareFromDaily(day stock.DailyBar, state CloseState, zone string, published model.Publication, version, reference string) (ShareQuote, error) {
	if day.Status != stock.Final && day.Status != stock.Provisional || day.Status == stock.Provisional && state == ReportedClose {
		return ShareQuote{}, model.ErrInvalidValue
	}
	price := day.Close.Source
	if day.Version != "" {
		if version != "" && version != day.Version {
			return ShareQuote{}, model.ErrVersionConflict
		}
		version = day.Version
	}
	q := ShareQuote{ID: day.ID, Basis: day.Basis, Closing: Closing{Date: day.Date, Zone: zone, Price: &price, State: state, Published: published, Version: version, Reference: reference}}
	if err := q.validateShare(); err != nil {
		return ShareQuote{}, err
	}
	q.Closing = q.Closing.clone()
	return q, nil
}

func (p ShareQuote) validateShare() error {
	if p.ID.Validate() != nil || p.ID.Asset != model.AssetStock {
		return model.ErrInvalidInstrumentID
	}
	if p.Basis != stock.Unadjusted && p.Basis != stock.Adjusted && p.Basis != "" {
		return stock.ErrPriceBasis
	}
	return p.Closing.validate()
}

type closeKey[K comparable] struct {
	Subject K
	Day     model.Date
}

// ConvertibleMarket 在同一来源标识下保留自有转债和正股的逐日版本。各行 Reference 分别指明原始依据。
type ConvertibleMarket struct {
	source string
	terms  *Convertibles
	bonds  map[closeKey[Key]][]ConvertibleQuote
	shares map[closeKey[model.InstrumentID]][]ShareQuote
}

// NewConvertibleMarket 创建本地行情档案。无正股报价时仍可单独读取转债原始行情。
func NewConvertibleMarket(source string, terms *Convertibles, quotes []ConvertibleQuote, shares []ShareQuote) (*ConvertibleMarket, error) {
	if err := checkSource(source); err != nil {
		return nil, err
	}
	if terms == nil || len(quotes) == 0 {
		return nil, model.ErrInvalidRequest
	}
	m := &ConvertibleMarket{source: source, terms: terms, bonds: make(map[closeKey[Key]][]ConvertibleQuote), shares: make(map[closeKey[model.InstrumentID]][]ShareQuote)}
	for i, p := range quotes {
		if p.Key.Validate() != nil || p.Face.Sign() <= 0 || p.Kind != Clean && p.Kind != Dirty {
			return nil, fmt.Errorf("bond close %d: %w", i, model.NewError(model.ErrData, ErrPriceBasis))
		}
		if err := p.Closing.validate(); err != nil {
			return nil, fmt.Errorf("bond close %d: %w", i, model.NewError(model.ErrData, err))
		}
		k := closeKey[Key]{p.Key, p.Date}
		p.Closing = p.Closing.clone()
		m.bonds[k] = append(m.bonds[k], p)
	}
	for i, p := range shares {
		if err := p.validateShare(); err != nil {
			return nil, fmt.Errorf("stock close %d: %w", i, model.NewError(model.ErrData, err))
		}
		k := closeKey[model.InstrumentID]{p.ID, p.Date}
		p.Closing = p.Closing.clone()
		m.shares[k] = append(m.shares[k], p)
	}
	return m, nil
}

var (
	// ErrCloseMissing 表示指定日期和截止时刻缺少可用收盘价。
	ErrCloseMissing = errors.New("same-day close unavailable")
	// ErrSuspended 表示相应证券停牌。原始表若有参考价，也不用来计算。
	ErrSuspended = errors.New("suspended security")
	// ErrClosePending 表示该版本行情尚未定稿。
	ErrClosePending = errors.New("preliminary closing price")
	// ErrZeroValue 表示转股价值为零，溢价率无定义。
	ErrZeroValue = errors.New("zero conversion value")
)

func selectClose[T interface{ edition() Edition }](rows []T, q ConversionQuery) (T, error) {
	var zero T
	i, err := choose(rows, func(v T) Edition { return v.edition() }, q.Date, q.AsOf)
	if err != nil {
		return zero, err
	}
	if i < 0 {
		return zero, ErrCloseMissing
	}
	chosen := rows[i].edition().Version
	for j, row := range rows {
		if j == i || row.edition().Version != chosen {
			continue
		}
		visible, err := row.edition().times().VisibleAt(q.AsOf)
		if err != nil {
			return zero, err
		}
		if visible {
			return zero, model.ErrVersionConflict
		}
	}
	return rows[i], nil
}

func (m *ConvertibleMarket) raw(q ConversionQuery) (ConvertibleQuote, error) {
	p, err := selectClose(m.bonds[closeKey[Key]{q.Key, q.Date}], q)
	if err != nil {
		return ConvertibleQuote{}, err
	}
	p.Closing = p.Closing.clone()
	return p, nil
}

// Quote 返回指定日可知的转债原始状态和价格。停牌、明确缺报价与无档案不同。
func (m *ConvertibleMarket) Quote(ctx context.Context, q ConversionQuery) (model.Result[ConvertibleQuote], error) {
	if m == nil || !q.valid() {
		return model.Result[ConvertibleQuote]{}, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return model.Result[ConvertibleQuote]{}, err
	}
	r := model.Result[ConvertibleQuote]{Meta: provenance(m.source, q.ID.Market, &model.DateRange{Start: q.Date, End: q.Date}), Completeness: model.Complete}
	r.Meta.Origin = model.OriginRaw
	p, err := m.raw(q)
	if errors.Is(err, ErrCloseMissing) {
		r.Completeness = model.NotCovered
	} else if err != nil {
		r.Completeness = model.Failed
		r.Failures = []model.Failure{{Instrument: &q.ID, Coverage: r.Meta.Coverage, Err: asFailure(err)}}
	} else {
		r.Records = []model.Record[ConvertibleQuote]{{Value: p}}
	}
	return r, r.Err()
}
