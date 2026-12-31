package bond

import (
	"errors"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// PaymentKind 区分利息、本金和其他条款产生的现金流。
type PaymentKind string

const (
	Coupon       PaymentKind = "coupon"
	Principal    PaymentKind = "principal"
	OtherPayment PaymentKind = "other"
)

func (k PaymentKind) valid() bool { return k == Coupon || k == Principal || k == OtherPayment }

// PaymentState 记录本版披露的支付进度，空值表示未核实。
type PaymentState string

const (
	Planned  PaymentState = "planned"
	Paid     PaymentState = "paid"
	Deferred PaymentState = "deferred"
	Canceled PaymentState = "canceled"
)

// Payment 只记明示的日期与金额。Amount 表示每 PerFace 面值的金额，币种同条款。
// 未披露的日期留空，特殊兑付和条件说明保存在 Notes。
type Payment struct {
	ID        string
	Kind      PaymentKind
	Due       model.Date `json:",omitempty"`
	Adjusted  model.Date `json:",omitempty"`
	PaidOn    model.Date `json:",omitempty"`
	State     PaymentState
	PerFace   model.Decimal
	Amount    *model.Decimal `json:",omitempty"`
	Reference string
	Notes     string
}

func (p Payment) validate(effective, known model.Date) error {
	if strings.TrimSpace(p.ID) == "" || !p.Kind.valid() || !validDates(p.Due, p.Adjusted, p.PaidOn) {
		return model.ErrData
	}
	if p.PerFace.Sign() < 0 || p.Amount != nil && p.PerFace.Sign() == 0 {
		return model.ErrInvalidValue
	}
	switch p.State {
	case Paid:
		if p.PaidOn > effective || p.PaidOn > known {
			return model.ErrInvalidTime
		}
	case "", Planned, Deferred, Canceled:
		if p.PaidOn != "" {
			return model.ErrData
		}
	default:
		return model.ErrData
	}
	return nil
}

// PaymentDate 指定要查询哪一种日期。三种日期互不替代。
type PaymentDate string

const (
	ContractDate PaymentDate = "contract"
	AdjustedDate PaymentDate = "adjusted"
	ActualDate   PaymentDate = "actual"
)

// PaymentFilter 的区间包含首尾日期，Kind 为空时查询全部类型。
type PaymentFilter struct {
	By    PaymentDate
	Dates model.DateRange
	Kind  PaymentKind
}

func (f PaymentFilter) valid() bool {
	return f.Dates.Validate() == nil && (f.Kind == "" || f.Kind.valid()) && (f.By == ContractDate || f.By == AdjustedDate || f.By == ActualDate)
}

func (f PaymentFilter) date(p Payment) model.Date {
	switch f.By {
	case ActualDate:
		return p.PaidOn
	case AdjustedDate:
		return p.Adjusted
	default:
		return p.Due
	}
}

// ErrScheduleIncomplete 与可确定的结果一起返回，表示未证明覆盖全部现金流。
var ErrScheduleIncomplete = errors.New("incomplete bond payment dates")

// Payments 返回确定落入区间的现金流。取消的原计划仍保留其合同日期和取消状态。
// 实付查询只纳入已证实的实际日期，不把未执行计划当成已付。
func (s Snapshot) Payments(f PaymentFilter) ([]Payment, error) {
	if !f.valid() {
		return nil, model.ErrInvalidRequest
	}
	incomplete := !s.ScheduleComplete
	var out []Payment
	for _, p := range s.Schedule {
		if f.Kind != "" && f.Kind != p.Kind {
			continue
		}
		d := f.date(p)
		if d == "" {
			if f.By != ActualDate || p.State == Paid || p.State == "" {
				incomplete = true
			}
			continue
		}
		if f.Dates.Contains(d) {
			p.Amount = clone(p.Amount)
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b Payment) int {
		if cmp := strings.Compare(string(f.date(a)), string(f.date(b))); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	if incomplete {
		return out, ErrScheduleIncomplete
	}
	return out, nil
}
