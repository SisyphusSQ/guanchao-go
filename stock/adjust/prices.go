package adjust

import (
	"context"
	"errors"
	"math/big"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Direction 决定省略基准日时的归一方向。
type Direction string

const (
	Original Direction = "original" // 只读原价，忽略复权配置。
	Forward  Direction = "forward"  // 前复权，默认取末次报价日为基准。
	Backward Direction = "backward" // 后复权，默认取首次报价日为基准。
)

// Query 指定价格区间、信息截止时点和输出精度。Base 留空才启用方向默认值。
// QuoteTimes 给出各日原价版本真正可用的时间。省略某日表示调用方已确认该版在
// 上海当地该日公开。更正或迟发版本须显式填入其实际公开时间。
// Suspended 明确列出停牌日，防止用来源填充的停牌占位价作为基准。
type Query struct {
	ID         model.InstrumentID
	Dates      model.DateRange
	AsOf       time.Time
	Direction  Direction
	Base       model.Date `json:",omitempty"`
	Scale      int
	Rounding   model.Rounding
	QuoteTimes map[model.Date]model.Publication
	Suspended  []model.Date
}

// Input 在本地推导与来源因子间二选一。本地须显式列出已核实的除权日，
// 非 nil 的空切片确认区间内无除权。不根据缺记录自动断定没有公司行动。
type Input struct {
	Actions *equity.Book
	ExDates []ExDate
	Factors *FactorBook
}

// OHLC 是以 Raw 同一币种、每股货币主单位表示的复权价。量额和换手始终只读原始记录。
type OHLC struct {
	Open, High, Low, Close model.Decimal
}

// Price 保留原价、报价依据及其可用时间。Ratio 是直接乘于原价的精确倍率。
// 原价查询只给 Raw。复权查询中没有可靠倍率或输出不精确时 Adjusted 为空。
type Price struct {
	Raw       stock.DailyBar
	Source    model.Provenance
	Published model.Publication
	Ratio     *big.Rat `json:",omitempty"`
	Adjusted  *OHLC    `json:",omitempty"`
}

// Series 是一个基准下的升序价格序列。Steps 为本地除权步骤，Factors 为来源因子，
// 两者不混用。Result.Failures 中的日期区间说明每项失败影响的范围。
type Series struct {
	Result       model.Result[Price]
	Direction    Direction
	AsOf         time.Time
	Base         model.Date `json:",omitempty"` // 原请求的基准日，Anchor 仅记录成功确定的日期。
	Anchor       model.Date `json:",omitempty"`
	Scale        int
	Rounding     model.Rounding
	Steps        []Step                `json:",omitempty"`
	ActionSource *model.Provenance     `json:",omitempty"`
	Factors      *model.Result[Factor] `json:",omitempty"`
}

var (
	// ErrAnchor 表示指定基准或默认端点缺少可确认的报价。
	ErrAnchor = errors.New("unavailable adjustment anchor")
	// ErrQuote 表示缺少可用的定稿原价或前收价。
	ErrQuote = errors.New("unavailable final unadjusted quote")
	// ErrTerms 表示事件条款缺失、适用范围不明或无法按统一公式处理。
	ErrTerms = errors.New("unsupported or incomplete adjustment terms")
)

func validateID(id model.InstrumentID) error {
	if err := id.Validate(); err != nil {
		return err
	}
	if id.Market != model.MarketCN || id.Asset != model.AssetStock ||
		(id.Venue != model.VenueXSHG && id.Venue != model.VenueXSHE && id.Venue != model.VenueBJSE) {
		return model.ErrUnsupported
	}
	return nil
}

func copyOf[T any](v *T) *T {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}

func single(day model.Date) model.DateRange {
	return model.DateRange{Start: day, End: day}
}

func fail[T any](r *model.Result[T], id model.InstrumentID, dates model.DateRange, object string, err error) {
	kind := model.ErrData
	if errors.Is(err, model.ErrNotCovered) || errors.Is(err, model.ErrTimeUncertain) ||
		errors.Is(err, ErrMissingFactor) || errors.Is(err, ErrAnchor) || errors.Is(err, ErrQuote) {
		kind = model.ErrNotCovered
	}
	r.Failures = append(r.Failures, model.Failure{Instrument: &id, Object: object,
		Coverage: model.Coverage{Market: id.Market, Dates: &dates}, Err: model.NewError(kind, err)})
}

func finish[T any](r model.Result[T]) (model.Result[T], error) {
	switch {
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case len(r.Records) == 0:
		r.Completeness = model.Failed
	default:
		r.Completeness = model.Partial
	}
	return r, r.Err()
}

func (q Query) validate(in Input) error {
	if err := validateID(q.ID); err != nil {
		return err
	}
	if q.Dates.Validate() != nil || q.AsOf.IsZero() {
		return model.ErrInvalidRequest
	}
	through, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	if err != nil || q.Dates.End > through {
		return model.ErrInvalidRequest
	}
	if q.Direction == Original {
		return nil
	}
	if q.Direction != Forward && q.Direction != Backward ||
		q.Base != "" && (q.Base.Validate() != nil || !q.Dates.Contains(q.Base)) ||
		q.Scale < 0 || q.Scale > model.MaxDecimalScale || q.Rounding > model.RoundTowardZero {
		return model.ErrInvalidRequest
	}
	if in.Factors != nil && (in.Actions != nil || in.ExDates != nil) {
		return model.ErrInvalidRequest
	}
	return nil
}

func (p *Price) apply(ratio *big.Rat, q Query) error {
	p.Ratio = new(big.Rat).Set(ratio)
	var adjusted OHLC
	for _, item := range []struct {
		raw model.Conversion
		dst *model.Decimal
	}{
		{p.Raw.Open, &adjusted.Open}, {p.Raw.High, &adjusted.High}, {p.Raw.Low, &adjusted.Low}, {p.Raw.Close, &adjusted.Close},
	} {
		n := *item.raw.Normalized.Number
		// 倍率为一时逐位保留原价，不对锚点或无事件区间做不必要的舍入。
		if ratio.Num().Cmp(ratio.Denom()) != 0 {
			v, err := model.FromRat(new(big.Rat).Mul(n.Rat(), ratio), q.Scale, q.Rounding)
			if err != nil {
				return err
			}
			n = v
		}
		*item.dst = n
	}
	p.Adjusted = &adjusted
	return nil
}

// Prices 使用 QueryDaily 的单证券未复权结果。原始输入始终不变，不联网、补价或换源。
// 显式锚点必须有当时可用的定稿原价。未能复权的行保留原价，调用方应同时检查错误。
func Prices(ctx context.Context, daily stock.DailyResult, q Query, in Input) (Series, error) {
	return prices(ctx, daily, q, in, nil, false)
}

// Preview 按调用时刻试算当前快照，允许有取得时刻的临时原价，保留原始 Status。
// AsOf 必须为空。没有公开时间依据的报价保留空 Published，不能用于历史回放。
// snapshot 非空时只使用该文件，in 留空。否则使用 in 的已核除权事件或因子账簿。
func Preview(ctx context.Context, daily stock.DailyResult, q Query, in Input, snapshot *model.Result[Factor]) (Series, error) {
	if !q.AsOf.IsZero() || q.Direction == Original || snapshot != nil && (in.Actions != nil || in.ExDates != nil || in.Factors != nil) {
		return Series{}, model.ErrInvalidRequest
	}
	q.AsOf = time.Now()
	return prices(ctx, daily, q, in, snapshot, true)
}

func prices(ctx context.Context, daily stock.DailyResult, q Query, in Input, snapshot *model.Result[Factor], preview bool) (Series, error) {
	var s Series
	if err := ctx.Err(); err != nil {
		return s, err
	}
	if err := q.validate(in); err != nil {
		return s, err
	}
	s.Direction, s.AsOf = q.Direction, q.AsOf
	if err := s.quotes(ctx, daily, q, preview); err != nil {
		return Series{}, err
	}
	if q.Direction != Original {
		if preview {
			s.Result.Meta.Source = "stock-adjust-preview"
		}
		s.Base, s.Scale, s.Rounding = q.Base, q.Scale, q.Rounding
		s.Anchor = s.anchor(q)
		switch {
		case s.Anchor == "":
			fail(&s.Result, q.ID, q.Dates, "anchor", ErrAnchor)
		case snapshot != nil:
			observed, err := copySnapshot(*snapshot, q)
			if err != nil {
				fail(&s.Result, q.ID, q.Dates, "snapshot", err)
			} else if err := s.applyFactors(ctx, q, observed); err != nil {
				return Series{}, err
			}
		case in.Factors != nil:
			if err := s.fromSource(ctx, q, in.Factors); err != nil {
				return Series{}, err
			}
		case in.ExDates == nil:
			fail(&s.Result, q.ID, q.Dates, "ex_dates", ErrMissingFactor)
		default:
			if err := s.fromActions(ctx, q, in); err != nil {
				return Series{}, err
			}
		}
	}
	r, err := finish(s.Result)
	s.Result = r
	return s, err
}
