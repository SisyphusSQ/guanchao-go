// Package rate 按产品、期限、适用日期和可知时点查询用户获准使用的人民币年化报价。
package rate

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Product 区分贷款市场报价、同业拆放及两个不同样本范围的回购定盘。
type Product string

const (
	LPR    Product = "LPR"
	Shibor Product = "Shibor"
	FR     Product = "FR"
	FDR    Product = "FDR"
)

// Tenor 是发布品种的期限，不能用天数近似月、年或五年以上。
type Tenor string

const (
	Overnight     Tenor = "ON"
	OneWeek       Tenor = "1W"
	TwoWeeks      Tenor = "2W"
	OneMonth      Tenor = "1M"
	ThreeMonths   Tenor = "3M"
	SixMonths     Tenor = "6M"
	NineMonths    Tenor = "9M"
	OneYear       Tenor = "1Y"
	FiveYearsPlus Tenor = "5YPlus"
)

// Frequency 指计划发布频率。交易日与工作日各按所属产品的发布安排解释。
type Frequency string

const (
	WorkingDay Frequency = "working_day"
	TradingDay Frequency = "trading_day"
	Monthly    Frequency = "monthly"
)

// Rule 描述制度口径。Clock 为已核实的上海当地常规时间，空值须查当期资料。
// 频率和时钟都不构成某一天实际发布的证据。
type Rule struct {
	Frequency Frequency
	Clock     string
}

// ErrTenor 表示该日期没有该产品期限，或自有资料没有覆盖它。
var ErrTenor = errors.New("rate tenor outside coverage")

func supported(p Product, t Tenor) bool {
	switch p {
	case LPR:
		return t == OneYear || t == FiveYearsPlus
	case Shibor:
		switch t {
		case Overnight, OneWeek, TwoWeeks, OneMonth, ThreeMonths, SixMonths, NineMonths, OneYear:
			return true
		}
	case FR, FDR:
		return t == Overnight || t == OneWeek || t == TwoWeeks
	}
	return false
}

// Describe 按适用日查报价机制。实际可用期还须与各版 Definition.Valid 取交集。
func Describe(p Product, t Tenor, date model.Date) (Rule, error) {
	if date.Validate() != nil || !supported(p, t) {
		return Rule{}, model.ErrInvalidRequest
	}
	switch p {
	case LPR:
		switch {
		case date < "2013-10-25" || date < "2019-08-20" && t == FiveYearsPlus:
			return Rule{}, ErrTenor
		case date < "2019-08-20":
			return Rule{Frequency: WorkingDay}, nil
		case date < "2022-01-20":
			return Rule{Monthly, "09:30"}, nil
		case date < "2024-07-22":
			return Rule{Monthly, "09:15"}, nil
		default:
			return Rule{Monthly, "09:00"}, nil
		}
	case Shibor:
		switch {
		case date < "2007-01-04":
			return Rule{}, ErrTenor
		case date < "2014-08-01":
			return Rule{TradingDay, "11:30"}, nil
		case date < "2017-01-03":
			return Rule{TradingDay, "09:30"}, nil
		default:
			return Rule{TradingDay, "11:00"}, nil
		}
	case FR:
		// 首发只含隔夜和七天，后续 FR014 的实际可用期由来源定义给出。
		if date < "2006-03-08" || t == TwoWeeks && date == "2006-03-08" {
			return Rule{}, ErrTenor
		}
	case FDR:
		if date < "2017-05-31" {
			return Rule{}, ErrTenor
		}
	}
	return Rule{Frequency: TradingDay}, nil
}
