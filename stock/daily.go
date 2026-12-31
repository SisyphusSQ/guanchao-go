// Package stock 定义股票行情查询。日线只接受来源明示的未复权原价。
package stock

import (
	"errors"
	"regexp"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// PriceBasis 是来源实际报告的价格口径，零值为未知。
type PriceBasis string

const (
	// Unadjusted 表示来源明确提供未复权价格。
	Unadjusted PriceBasis = "unadjusted"
	// Adjusted 表示已复权价格，不能用作原价。
	Adjusted PriceBasis = "adjusted"
)

// BarStatus 是来源在该周期的完成标记，不能从采集时间推断。
type BarStatus string

const (
	// Final 表示来源已确认本周期结束。
	Final BarStatus = "final"
	// Provisional 表示尚未定稿，后续可能变化。
	Provisional BarStatus = "provisional"
)

// DailyInput 是适配器映射的单条来源记录，按来源单位和精度填写。
// 价格分母为每股，Lot 仅用于把手数换成股数。Turnover 表示换手率。
type DailyInput struct {
	ID                     model.InstrumentID
	Date                   model.Date
	Basis                  PriceBasis
	Status                 BarStatus
	Open, High, Low, Close model.Value
	Volume, Amount         model.Value
	Turnover               *model.Value
	Lot                    *model.QuantitySpec
	Version                string // 可选的公开来源版本标识，不能填写地址或凭据。
	pageLimit              int    // 由 LimitDailyPage 在取页时写入。
}

// DailyBar 保留原始口径与精确换算。价格为每股货币主单位，数量为股，
// 成交额为同币种主单位，换手率为小数比率。
type DailyBar struct {
	ID                     model.InstrumentID
	Date                   model.Date
	Basis                  PriceBasis
	Status                 BarStatus
	Open, High, Low, Close model.Conversion
	Volume, Amount         model.Conversion
	Turnover               *model.Conversion
	Version                string
	MaxRows                int // 每次取页上限。0 表示适配器未声明。
}

var (
	// ErrPriceBasis 表示未能确认是未复权原价。
	ErrPriceBasis = errors.New("unadjusted price required")
	// ErrConflict 表示相同证券和交易日存在不同的来源记录。
	ErrConflict = errors.New("conflicting daily records")
	// ErrMissingDay 表示本次返回未包含调用方声明的应有日期。
	ErrMissingDay = errors.New("missing expected day")
	// ErrUnexpectedDay 表示返回了应有日期集之外的日线。
	ErrUnexpectedDay = errors.New("unexpected day")
	// ErrSourceLimit 表示来源返回数量触及限制，无法确认已取完。
	ErrSourceLimit = errors.New("unconfirmed daily source boundary")
)

// FieldError 标识首个不满足日线契约的字段，不回显来源值。
type FieldError struct {
	Field string
	cause error
}

// Error 只显示公开字段名。
func (e *FieldError) Error() string { return "stock.daily: " + e.Field }

// Unwrap 允许调用方按模型错误或领域错误判断。
func (e *FieldError) Unwrap() error { return e.cause }

func fieldError(field string, cause error) error {
	kind := model.ErrData
	if errors.Is(cause, model.ErrUnsupported) {
		kind = model.ErrUnsupported
	}
	return model.NewError(kind, &FieldError{Field: field, cause: cause})
}

var versionName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// NormalizeDaily 校验一条实际来源数据。缺列、单位不确定或无法精确换算时
// 返回可由 errors.As 提取的 *FieldError。不会修改原始数字或推测每手数量。
func NormalizeDaily(in DailyInput) (DailyBar, error) {
	if err := in.ID.Validate(); err != nil {
		return DailyBar{}, fieldError("id", err)
	}
	if in.ID.Asset != model.AssetStock {
		return DailyBar{}, fieldError("id", model.ErrInvalidInstrumentID)
	}
	if err := in.Date.Validate(); err != nil {
		return DailyBar{}, fieldError("date", err)
	}
	if in.Basis == Adjusted {
		return DailyBar{}, fieldError("basis", errors.Join(ErrPriceBasis, model.ErrUnsupported))
	}
	if in.Basis != Unadjusted {
		return DailyBar{}, fieldError("basis", ErrPriceBasis)
	}
	if in.Status != Final && in.Status != Provisional {
		return DailyBar{}, fieldError("status", model.ErrInvalidValue)
	}
	if in.Version != "" && !versionName.MatchString(in.Version) {
		return DailyBar{}, fieldError("version", model.ErrInvalidValue)
	}

	bar := DailyBar{ID: in.ID, Date: in.Date, Basis: in.Basis, Status: in.Status, Version: in.Version, MaxRows: in.pageLimit}
	for _, f := range []struct {
		name  string
		value model.Value
		to    model.Unit
		dst   *model.Conversion
	}{
		{"open", in.Open, model.UnitCurrency, &bar.Open},
		{"high", in.High, model.UnitCurrency, &bar.High},
		{"low", in.Low, model.UnitCurrency, &bar.Low},
		{"close", in.Close, model.UnitCurrency, &bar.Close},
		{"volume", in.Volume, model.UnitShare, &bar.Volume},
		{"amount", in.Amount, model.UnitCurrency, &bar.Amount},
	} {
		var spec *model.QuantitySpec
		if f.to == model.UnitShare {
			// 通用单位还允许合约张数到股的换算。股票日线不接受该计量。
			if f.value.Unit == model.UnitContract {
				return DailyBar{}, fieldError(f.name, model.ErrUnitMismatch)
			}
			spec = in.Lot
		}
		c, err := f.value.Convert(f.to, spec)
		if err != nil {
			return DailyBar{}, fieldError(f.name, err)
		}
		if f.to == model.UnitCurrency && f.value.Currency != in.Open.Currency {
			return DailyBar{}, fieldError(f.name, model.ErrInvalidCurrency)
		}
		n := c.Normalized.Number
		if n == nil || n.Sign() < 0 || n.Sign() == 0 && f.name != "amount" && f.name != "volume" {
			return DailyBar{}, fieldError(f.name, model.ErrInvalidValue)
		}
		*f.dst = c
	}

	open, closePrice := *bar.Open.Normalized.Number, *bar.Close.Normalized.Number
	if high := bar.High.Normalized.Number; high.Cmp(open) < 0 || high.Cmp(closePrice) < 0 {
		return DailyBar{}, fieldError("high", model.ErrInvalidValue)
	}
	if low := bar.Low.Normalized.Number; low.Cmp(open) > 0 || low.Cmp(closePrice) > 0 {
		return DailyBar{}, fieldError("low", model.ErrInvalidValue)
	}
	if in.Turnover != nil {
		c, err := in.Turnover.Convert(model.UnitRatio, nil)
		if err != nil {
			return DailyBar{}, fieldError("turnover", err)
		}
		if n := c.Normalized.Number; n != nil && n.Sign() < 0 {
			return DailyBar{}, fieldError("turnover", model.ErrInvalidValue)
		}
		bar.Turnover = &c
	}
	return bar, nil
}
