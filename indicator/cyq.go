package indicator

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/SisyphusSQ/guanchao-go/equity"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/stock/adjust"
)

// CYQInput 只使用本地记录。Daily 须已核对应报日期，Adjustment 必须能将
// 全部定稿原价换到首个报价日的口径。QuoteTimes、Suspended 语义与 adjust.Query 一致。
type CYQInput struct {
	Daily      stock.DailyResult
	Capital    *equity.CapitalBook
	Adjustment adjust.Input
	AsOf       time.Time
	QuoteTimes map[model.Date]model.Publication
	Suspended  []model.Date
}

// CYQParams 指定股本范围、价格小数位数、换手衰减系数和最少正成交日数。
// 价格档距为 10 的负 Scale 次方。Decay 取 (0,1]，1 表示按原换手率替换。
type CYQParams struct {
	Class          equity.ShareClass
	Scope          equity.FloatScope
	Scale          int
	Decay          model.Decimal
	MinTradingDays int
}

// CYQDay 保留当日股本版本、同一锚点的成本价档、实际换手率及模型替换比例。
// 首个正成交日初始化整个分布，该日 Replacement 为 1。
type CYQDay struct {
	Shares                equity.Shares
	Low, High, Close      model.Decimal
	Turnover, Replacement *big.Rat
}

// CostBand 表示一段连续等权价档，含两端。Weight 是整段权重，PerTick 为每档权重。
type CostBand struct {
	Low, High       model.Decimal
	Weight, PerTick *big.Rat
}

// CostInterval 是成本分布等尾区间。Concentration 为区间宽度除以两端之和。
type CostInterval struct {
	Low, High     model.Decimal
	Concentration *big.Rat
}

// CYQEstimate 是最后报价日的模型估算，不代表任何账户或真实持仓。
// AverageCost 为每股货币主单位，ProfitRatio 是成本严格低于收盘价的估计权重。
type CYQEstimate struct {
	Date                     model.Date
	Estimated                bool
	Distribution             []CostBand
	Peaks                    []CostBand
	AverageCost, ProfitRatio *big.Rat
	Cost70, Cost90           CostInterval
}

// CYQResult 记录请求覆盖、参数与逐行证据。Days 和 Prices.Result.Records 升序对齐。
// 失败时 Estimate 为空，已取得的证据可用于定位缺口。
type CYQResult struct {
	Method        string
	ID            model.InstrumentID
	Dates         model.DateRange
	Params        CYQParams
	Currency      model.Currency
	Prices        adjust.Series
	CapitalSource string
	Days          []CYQDay
	Estimate      *CYQEstimate
}

var (
	// ErrCYQHistory 表示历史报价、覆盖证明或有成交的天数不足。
	ErrCYQHistory = fmt.Errorf("筹码估算缺少完整历史: %w", model.ErrNotCovered)
	// ErrCYQFloat 表示缺少当日可用的正流通股本。
	ErrCYQFloat = fmt.Errorf("缺少有效流通股本: %w", model.ErrNotCovered)
	// ErrCYQTurnover 表示原始成交量超过选定流通量，本模型无法识别重复换手。
	ErrCYQTurnover = fmt.Errorf("换手率超出筹码模型范围: %w", model.ErrData)
)

// CYQ 按交易日复算均匀价档模型的期末筹码分布。只调用本地复权和股本账簿。
// 未确认的股本、缺报及复权错误均不会由其他日期的数值替代。
func CYQ(ctx context.Context, in CYQInput, p CYQParams) (CYQResult, error) {
	out := CYQResult{Method: "cyq.uniform.v1", Params: p}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if p.MinTradingDays < 1 || p.Scale < 0 || p.Scale > model.MaxDecimalScale || p.Decay.Sign() <= 0 || p.Decay.Cmp(model.DecimalFromInt(1)) > 0 {
		return out, model.ErrInvalidRequest
	}
	r := in.Daily.Result
	if err := r.Err(); err != nil {
		return out, errors.Join(ErrCYQHistory, err)
	}
	if !in.Daily.ExpectedChecked || len(in.Daily.Gaps) > 0 || len(in.Daily.Conflicts) > 0 || len(r.Records) == 0 {
		return out, ErrCYQHistory
	}
	if r.Meta.Coverage.Dates == nil {
		return out, model.ErrInvalidResult
	}
	out.ID, out.Dates = r.Records[0].Value.ID, *r.Meta.Coverage.Dates
	if in.Capital == nil {
		return out, ErrCYQFloat
	}
	q := adjust.Query{ID: out.ID, Dates: out.Dates, AsOf: in.AsOf, Direction: adjust.Backward,
		Scale: p.Scale, Rounding: model.RoundHalfEven, QuoteTimes: in.QuoteTimes, Suspended: in.Suspended}
	var err error
	out.Prices, err = adjust.Prices(ctx, in.Daily, q, in.Adjustment)
	if err != nil {
		return out, err
	}
	decay := p.Decay.Rat()
	traded := 0
	for _, record := range out.Prices.Result.Records {
		row := record.Value
		date := row.Raw.Date
		balance, err := in.Capital.Shares(ctx, equity.ShareQuery{ID: out.ID, Date: date, AsOf: in.AsOf, Class: p.Class, Scope: p.Scope})
		if err != nil {
			if errors.Is(err, model.ErrNotCovered) {
				err = errors.Join(ErrCYQFloat, err)
			}
			return out, fmt.Errorf("CYQ %s: %w", date, err)
		}
		out.CapitalSource = balance.Meta.Source
		out.Currency = row.Raw.Close.Normalized.Currency
		day, err := newCYQDay(row, balance.Records[0].Value, p.Scale)
		if err != nil {
			return out, fmt.Errorf("CYQ %s: %w", date, err)
		}
		day.Replacement = new(big.Rat).Mul(day.Turnover, decay)
		if day.Turnover.Sign() > 0 {
			if traded == 0 {
				day.Replacement.SetInt64(1)
			}
			traded++
		}
		out.Days = append(out.Days, day)
	}
	if traded < p.MinTradingDays {
		return out, ErrCYQHistory
	}
	out.Estimate, err = distribution(ctx, out.Days, p.Scale)
	return out, err
}

func newCYQDay(price adjust.Price, shares equity.Shares, scale int) (CYQDay, error) {
	if shares.Circulating.Number.Sign() <= 0 {
		return CYQDay{}, ErrCYQFloat
	}
	volume := price.Raw.Volume.Normalized.Number
	if volume.Cmp(*shares.Circulating.Number) > 0 {
		return CYQDay{}, ErrCYQTurnover
	}
	d := CYQDay{Shares: shares, Turnover: new(big.Rat).Quo(volume.Rat(), shares.Circulating.Number.Rat())}
	// 复权倍率为 1 时 adjust 保留原精度。这里让这些报价也使用相同格距。
	a := price.Adjusted
	for i, x := range [...]model.Decimal{a.Low, a.High, a.Close} {
		rounded, err := x.Round(scale, model.RoundHalfEven)
		if err != nil {
			return CYQDay{}, err
		}
		if rounded.Sign() <= 0 {
			return CYQDay{}, model.ErrInexact
		}
		dst := [...]*model.Decimal{&d.Low, &d.High, &d.Close}
		*dst[i] = rounded
	}
	return d, nil
}
