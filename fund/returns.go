package fund

import (
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Period 指明完整观察日序列代表的期限。
type Period string

const (
	OneDay         Period = "one_day"
	Interval       Period = "interval"
	YearToDate     Period = "year_to_date"
	SinceInception Period = "since_inception"
)

// ReturnMethod 是本地计算口径。分红再投使用当日除息后单位净值，不代表实际到账收益。
type ReturnMethod string

const (
	UnitChange      ReturnMethod = "unit_change"
	CashReturn      ReturnMethod = "cash_return"
	Reinvested      ReturnMethod = "reinvested"
	MoneyIncome     ReturnMethod = "money_income"
	MoneyReinvested ReturnMethod = "money_reinvested"
)

// RankQuery 指定可比样本和完整估值日历。Days[0] 为收益基准日，之后各日计入收益。
// 货币类按连续自然日。Categories 是完整标签集合，Class 为份额类别。
type RankQuery struct {
	Samples    []ShareKey
	Categories []Category
	Class      string
	Currency   model.Currency
	Days       []model.Date
	Period     Period
	Method     ReturnMethod
	AsOf       time.Time
}

func categorySet(c []Category) []Category {
	out := slices.Clone(c)
	slices.Sort(out)
	return slices.Compact(out)
}

func (q RankQuery) describe() (guanchao.Scope, error) {
	bad := guanchao.Scope{}
	if len(q.Samples) == 0 || len(q.Days) < 2 || !navDays(q.Days) || q.AsOf.IsZero() ||
		strings.TrimSpace(q.Class) == "" || q.Currency.Validate() != nil || len(q.Categories) == 0 ||
		slices.ContainsFunc(q.Categories, func(c Category) bool { return strings.TrimSpace(string(c)) == "" }) {
		return bad, model.ErrInvalidRequest
	}
	seen := map[ShareKey]bool{}
	for _, k := range q.Samples {
		if k.Validate() != nil || k.Market != q.Samples[0].Market || seen[k] {
			return bad, model.ErrInvalidRequest
		}
		seen[k] = true
	}
	switch q.Period {
	case OneDay:
		if len(q.Days) != 2 {
			return bad, model.ErrInvalidRequest
		}
	case YearToDate:
		year, _ := strconv.Atoi(string(q.Days[0][:4]))
		last, _ := strconv.Atoi(string(q.Days[len(q.Days)-1][:4]))
		if last != year+1 || q.Days[0][5:7] != "12" || q.Days[1][:4] != q.Days[len(q.Days)-1][:4] {
			return bad, model.ErrInvalidRequest
		}
	case SinceInception, Interval:
	default:
		return bad, model.ErrInvalidRequest
	}
	money := slices.Contains(q.Categories, MoneyMarket)
	switch q.Method {
	case MoneyIncome, MoneyReinvested:
		if !money {
			return bad, model.ErrInvalidRequest
		}
		for i, d := range q.Days[1:] {
			next, err := q.Days[i].AddDays(1)
			if err != nil || d != next {
				return bad, model.ErrInvalidRequest
			}
		}
	case CashReturn, UnitChange, Reinvested:
		if money {
			return bad, model.ErrInvalidRequest
		}
	default:
		return bad, model.ErrInvalidRequest
	}
	return navScope(q.Samples[0].Market, q.Days), nil
}

// 只在最终展示时舍入。排序和并列判定使用同一精确分数。
func (q RankQuery) performance(rows []NAVRecord) (*big.Rat, Reason, model.Date) {
	if rows[0].Money != nil {
		return q.moneyReturn(rows)
	}
	one := big.NewRat(1, 1)
	growth := big.NewRat(1, 1)
	cash := new(big.Rat)
	for i, r := range rows {
		v := r.Values
		if v.Unit == nil {
			return nil, MissingNAV, r.Day
		}
		if v.Unit.Sign() == 0 {
			return nil, InvalidNAV, r.Day
		}
		if i == 0 || q.Method == UnitChange {
			continue
		}
		if v.Dividend == nil {
			return nil, UnknownDividend, r.Day
		}
		payment := new(big.Rat).Quo(v.Dividend.Cash.Rat(), v.Dividend.PerShares.Rat())
		if q.Method == CashReturn {
			cash.Add(cash, payment)
		} else {
			factor := new(big.Rat).Add(v.Unit.Rat(), payment)
			growth.Mul(growth, factor.Quo(factor, rows[i-1].Values.Unit.Rat()))
		}
	}
	if q.Method != Reinvested {
		end := rows[len(rows)-1].Values.Unit.Rat()
		growth.Quo(end.Add(end, cash), rows[0].Values.Unit.Rat())
	}
	return growth.Sub(growth, one), "", ""
}

func (q RankQuery) moneyReturn(rows []NAVRecord) (*big.Rat, Reason, model.Date) {
	growth := big.NewRat(1, 1)
	one := big.NewRat(1, 1)
	base := rows[0].Money.Principal
	for i, r := range rows {
		m := r.Money
		if m.IncomePerTenThousand == nil {
			return nil, MissingNAV, r.Day
		}
		if m.Principal == nil || base.Cmp(*m.Principal) != 0 {
			return nil, UnknownBasis, r.Day
		}
		if i == 0 {
			continue
		}
		divisor := new(big.Rat).Mul(big.NewRat(10000, 1), m.Principal.Rat())
		rate := new(big.Rat).Quo(m.IncomePerTenThousand.Rat(), divisor)
		if q.Method == MoneyIncome {
			growth.Add(growth, rate)
		} else {
			if strings.TrimSpace(m.DailyReinvestmentRef) == "" {
				return nil, UnknownBasis, r.Day
			}
			growth.Mul(growth, rate.Add(one, rate))
		}
	}
	return growth.Sub(growth, one), "", ""
}
