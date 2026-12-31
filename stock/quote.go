package stock

import (
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// QuoteFields 保留来源实际报告的列。nil 表示没有该列。估值倍数只接受原值 UnitRatio。
// PreviousClose 是来源的昨收或参考价，不能用前一行情行的最新价代填。
type QuoteFields[T any] struct {
	Last, PreviousClose, Open, High, Low         *T
	Change, ChangeRate, Volume, Amount, Turnover *T
	UpperLimit, LowerLimit                       *T
	PETTM, PB                                    *T
}

// QuoteInput 是来源在一个公开版本下的一只股票的报告。Date 和 At 属于实际报价，
// 不随请求日更新。仅来源明示当日没有报价时才设 NoQuote，此时 Date 填请求日。
type QuoteInput struct {
	ID      model.InstrumentID
	Version string
	Date    model.Date
	At      *model.Instant
	Basis   PriceBasis
	NoQuote bool
	Fields  QuoteFields[model.Value]
	Lot     *model.QuantitySpec
}

// Freshness 只比较实际报价和调用方指定的时间边界。
type Freshness string

const (
	FreshnessUnknown Freshness = "unknown"
	InWindow         Freshness = "in_window"
	Stale            Freshness = "stale"
)

// Delivery 表示来源明示的延迟情况。零延迟声明不构成实时行情使用权。
type Delivery string

const (
	DelayUnknown Delivery = "unknown"
	NoDelay      Delivery = "no_delay"
	Delayed      Delivery = "delayed"
)

// Quote 保留未复权原价、原单位与换算。每条记录自带完整出处，含已知的采集时间和延迟。
// NoQuote 为真时仍可含来源报告的昨收或限制价。
type Quote struct {
	ID        model.InstrumentID
	Version   string
	Date      model.Date
	At        *model.Instant
	Basis     PriceBasis
	NoQuote   bool
	Fields    QuoteFields[model.Conversion]
	Meta      model.Provenance
	Delivery  Delivery
	Freshness Freshness
}

// QuoteWindow 指定一个快照的业务日、公开版本和观察时点。FreshSince 是可选的
// 有效报价下界，留空时当日报价的新旧未知。AsOf 不替调用方证明历史数据可见性。
type QuoteWindow struct {
	Day        model.Date
	Version    string
	AsOf       time.Time
	FreshSince time.Time
}

func (q QuoteWindow) valid() bool {
	if q.Day.Validate() != nil || !versionName.MatchString(q.Version) || q.AsOf.IsZero() || q.FreshSince.After(q.AsOf) {
		return false
	}
	day, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	return err == nil && day == q.Day
}

func quoteField(name string, cause error) *model.QueryError {
	return model.NewError(model.ErrData, &QuoteFieldError{Field: name, cause: cause})
}

// QuoteFieldError 只显示失败的公开字段名，保留原错误供 errors.Is 使用。
type QuoteFieldError struct {
	Field string
	cause error
}

func (e *QuoteFieldError) Error() string { return "stock.quote: " + e.Field }
func (e *QuoteFieldError) Unwrap() error { return e.cause }

func (q QuoteWindow) normalize(in QuoteInput, meta model.Provenance) (Quote, *model.QueryError) {
	if in.Version != q.Version {
		return Quote{}, model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged)
	}
	if meta.Origin != model.OriginRaw || meta.Coverage.Dates == nil || !meta.Coverage.Dates.Contains(q.Day) {
		return Quote{}, model.NewError(model.ErrProtocol, model.ErrInvalidResult)
	}
	if in.Date.Validate() != nil || in.Date > q.Day || in.NoQuote && in.Date != q.Day {
		return Quote{}, quoteField("date", model.ErrInvalidTime)
	}
	if in.Basis != Unadjusted {
		return Quote{}, quoteField("basis", ErrPriceBasis)
	}
	v := Quote{ID: in.ID, Version: in.Version, Date: in.Date, At: copyOf(in.At), Basis: in.Basis,
		Meta: meta, NoQuote: in.NoQuote, Freshness: FreshnessUnknown, Delivery: DelayUnknown}
	if d := meta.Delay; d != nil {
		v.Delivery = Delayed
		if *d == 0 {
			v.Delivery = NoDelay
		}
	}
	if in.Date < q.Day {
		v.Freshness = Stale
	}
	if in.At != nil {
		at := in.At.Time()
		d, err := model.DateAt(at, "Asia/Shanghai")
		if err != nil || d != in.Date || in.At.String() == "" || in.NoQuote || at.After(q.AsOf) ||
			meta.Collected != nil && at.After(meta.Collected.Time()) || meta.Precision == model.PrecisionDate {
			return Quote{}, quoteField("at", model.ErrInvalidTime)
		}
		if in.Date == q.Day && !q.FreshSince.IsZero() {
			v.Freshness = InWindow
			if at.Before(q.FreshSince) {
				v.Freshness = Stale
			}
		}
	}
	if err := v.convert(in); err != nil {
		return Quote{}, err
	}
	return v, nil
}

func (v *Quote) convert(in QuoteInput) *model.QueryError {
	f, dst := in.Fields, &v.Fields
	var currency model.Currency
	for _, field := range []struct {
		name string
		from *model.Value
		to   model.Unit
		out  **model.Conversion
	}{
		{"last", f.Last, model.UnitCurrency, &dst.Last},
		{"previous_close", f.PreviousClose, model.UnitCurrency, &dst.PreviousClose},
		{"open", f.Open, model.UnitCurrency, &dst.Open},
		{"high", f.High, model.UnitCurrency, &dst.High},
		{"low", f.Low, model.UnitCurrency, &dst.Low},
		{"change", f.Change, model.UnitCurrency, &dst.Change},
		{"change_rate", f.ChangeRate, model.UnitRatio, &dst.ChangeRate},
		{"volume", f.Volume, model.UnitShare, &dst.Volume},
		{"amount", f.Amount, model.UnitCurrency, &dst.Amount},
		{"turnover", f.Turnover, model.UnitRatio, &dst.Turnover},
		{"upper_limit", f.UpperLimit, model.UnitCurrency, &dst.UpperLimit},
		{"lower_limit", f.LowerLimit, model.UnitCurrency, &dst.LowerLimit},
		{"pe_ttm", f.PETTM, model.UnitRatio, &dst.PETTM},
		{"pb", f.PB, model.UnitRatio, &dst.PB},
	} {
		if field.from == nil {
			continue
		}
		var spec *model.QuantitySpec
		switch field.to {
		case model.UnitRatio:
			// 市盈率、市净率是倍数，不能套用涨跌幅和换手率的百分数换算。
			if (field.name == "pe_ttm" || field.name == "pb") && field.from.Unit != model.UnitRatio {
				return quoteField(field.name, model.ErrUnitMismatch)
			}
		case model.UnitCurrency:
			if currency != "" && field.from.Currency != currency {
				return quoteField(field.name, model.ErrInvalidCurrency)
			}
			currency = field.from.Currency
		case model.UnitShare:
			if field.from.Unit != model.UnitLot && field.from.Unit != model.UnitShare && field.from.Unit != model.UnitTenThousandShares {
				return quoteField(field.name, model.ErrUnitMismatch)
			}
			spec = in.Lot
		}
		c, err := field.from.Convert(field.to, spec)
		if err != nil {
			return quoteField(field.name, err)
		}
		if n := c.Normalized.Number; n != nil {
			switch field.name {
			case "change", "change_rate", "pe_ttm", "pb":
				// 涨跌和估值倍数可以为负。
			case "last", "open", "high", "low":
				if n.Sign() <= 0 || in.NoQuote {
					return quoteField(field.name, model.ErrInvalidValue)
				}
			default:
				if n.Sign() < 0 {
					return quoteField(field.name, model.ErrInvalidValue)
				}
			}
		}
		*field.out = &c
	}
	if !in.NoQuote && amountOf(dst.Last) == nil {
		return quoteField("last", model.ErrInvalidValue)
	}
	high, low := amountOf(dst.High), amountOf(dst.Low)
	for _, c := range []*model.Conversion{dst.Last, dst.Open} {
		if n := amountOf(c); n != nil && (high != nil && high.Cmp(*n) < 0 || low != nil && low.Cmp(*n) > 0) {
			return quoteField("range", model.ErrInvalidValue)
		}
	}
	return nil
}

func amountOf(c *model.Conversion) *model.Decimal {
	if c == nil {
		return nil
	}
	return c.Normalized.Number
}

var (
	// ErrDuplicateQuote 表示同一快照中同一个标的重复返回。
	ErrDuplicateQuote = errors.New("duplicate quote")
	// ErrMissingQuote 表示预期标的没有上报，也没有声明当日无报价。
	ErrMissingQuote = errors.New("missing quote")
)
