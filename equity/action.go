// Package equity 按公开时间复原调用方自有的公司行为披露，分开查询方案和已生效事件。
package equity

import (
	"errors"
	"math/big"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Stage 记录方案的当前披露状态。即使已发布实施公告，也要逐项检查相应日期。
type Stage string

const (
	Proposed    Stage = "proposed"    // 预案。
	Revised     Stage = "revised"     // 调整后的预案。
	Approved    Stage = "approved"    // 审议通过。
	Postponed   Stage = "postponed"   // 延期，停止沿用旧日期。
	Cancelled   Stage = "cancelled"   // 取消。
	Implemented Stage = "implemented" // 正式实施条款，实际生效仍受日期限制。
)

// Kind 区分现金、股份分派、配股和增发。
type Kind string

const (
	CashDividend   Kind = "cash_dividend"  // 每 Base 股派现金额。
	BonusShares    Kind = "bonus_shares"   // 每 Base 股送股数量。
	Capitalization Kind = "capitalization" // 每 Base 股由公积金转增的数量。
	RightsIssue    Kind = "rights_issue"   // 每 Base 股可认配的数量。
	Placement      Kind = "placement"      // 增发股数，属于总量，无每股基数。
	Split          Kind = "split"          // 每 Base 股拆并后的总股数，与新增股数分开。
)

// TaxBasis 标识来源给出的现金分红税务口径。零值表示未注明，不能当成税前金额。
type TaxBasis string

const (
	Gross TaxBasis = "gross" // 含税。
	Net   TaxBasis = "net"   // 已扣税，只记录来源明确给出的口径。
)

// Dates 分别保存各项业务日期，未披露的字段留空，不由其他日期推算。
type Dates struct {
	Effective model.Date `json:",omitempty"` // 实施日。
	Record    model.Date `json:",omitempty"` // 权益登记日。
	Ex        model.Date `json:",omitempty"` // 除权除息日。
	Listing   model.Date `json:",omitempty"` // 新增股份上市日。
	Credit    model.Date `json:",omitempty"` // 该项现金或股份到账日。
}

// Action 表示一个方案中的独立项目，Reference 可指向与主公告不同的公开依据。
// Base 是每若干股的原始股数，Amount 为对应金额或股数，增发直接填写总股数。
// Price 是配股或增发每股发行价。Issued 另存配股、送股或转增已确认的新增股数总量，不按分派比例推算。
// Planned 只保留计划，Dates 只填具有实施依据的业务日期，两者不相互补齐。
type Action struct {
	Kind      Kind
	Reference string         `json:",omitempty"`
	Base      *model.Decimal `json:",omitempty"`
	Amount    model.Value
	Tax       TaxBasis     `json:",omitempty"`
	Price     *model.Value `json:",omitempty"`
	Issued    *model.Value `json:",omitempty"`
	Planned   Dates
	Dates     Dates
}

// ErrMissingBase 表示原始每若干股的基数缺失或无效，不能默认为每股或每十股。
var ErrMissingBase = errors.New("missing or invalid share basis")

// ErrMissingDate 表示实施方案缺少所查业务日期，无法确认该项是否在范围内。
var ErrMissingDate = errors.New("unconfirmed event date")

func (k Kind) valid() bool {
	switch k {
	case CashDividend, BonusShares, Capitalization, RightsIssue, Placement, Split:
		return true
	}
	return false
}

func (d Dates) validate() error {
	for _, day := range []model.Date{d.Effective, d.Record, d.Ex, d.Listing, d.Credit} {
		if day != "" && day.Validate() != nil {
			return model.ErrInvalidTime
		}
	}
	return nil
}

func (a Action) clone() Action {
	a.Base = copyOf(a.Base)
	a.Amount.Number = copyOf(a.Amount.Number)
	if a.Price != nil {
		a.Price = copyOf(a.Price)
		a.Price.Number = copyOf(a.Price.Number)
	}
	if a.Issued != nil {
		a.Issued = copyOf(a.Issued)
		a.Issued.Number = copyOf(a.Issued.Number)
	}
	return a
}

func copyOf[T any](v *T) *T {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}

func shareCount(v model.Value) bool {
	return v.Validate() == nil && v.Unit == model.UnitShare && v.Number != nil &&
		v.Number.Sign() > 0 && v.Number.Rat().IsInt()
}

// PerShare 以精确有理数返回每股现金（币种主单位）或每股对应的股数。
// 不执行汇兑、税费或账户层面的零股处理。增发总量没有每股分派口径。
func (a Action) PerShare() (*big.Rat, error) {
	if !a.Kind.valid() || a.Kind == Placement {
		return nil, model.ErrInvalidRequest
	}
	if a.Base == nil || a.Base.Sign() <= 0 || !a.Base.Rat().IsInt() {
		return nil, ErrMissingBase
	}
	if err := a.Amount.Validate(); err != nil {
		return nil, err
	}
	if a.Amount.Number == nil || a.Amount.Number.Sign() <= 0 {
		return nil, model.ErrInvalidValue
	}
	n := a.Amount.Number
	if a.Kind == CashDividend {
		money, err := a.Amount.Convert(model.UnitCurrency, nil)
		if err != nil {
			return nil, err
		}
		n = money.Normalized.Number
	} else if a.Amount.Unit != model.UnitShare {
		return nil, model.ErrUnitMismatch
	}
	return new(big.Rat).Quo(n.Rat(), a.Base.Rat()), nil
}

// Event 是指定业务日发生的单项行动。Action 原样保留，PerShare 口径同 Action.PerShare。
// IssuePrice 是主币种单位的每股发行价。Issue 非空时仅供排查原始记录，不能用于计算。
type Event struct {
	Disclosure
	Action     Action
	Date       model.Date
	By         DateKind
	PerShare   *big.Rat     `json:",omitempty"`
	IssuePrice *model.Value `json:",omitempty"`
	Issue      string       `json:",omitempty"`
}

func (e *Event) normalize() error {
	a := e.Action
	if a.Tax != "" && (a.Kind != CashDividend || a.Tax != Gross && a.Tax != Net) {
		return model.ErrInvalidValue
	}
	if a.Kind == Placement {
		if a.Base != nil || !shareCount(a.Amount) {
			return model.ErrInvalidValue
		}
	} else {
		perShare, err := a.PerShare()
		if err != nil {
			return err
		}
		e.PerShare = perShare
	}
	if a.Issued != nil {
		if a.Kind != RightsIssue && a.Kind != BonusShares && a.Kind != Capitalization || !shareCount(*a.Issued) {
			return model.ErrInvalidValue
		}
	}
	if a.Price != nil {
		if a.Kind != Placement && a.Kind != RightsIssue || a.Price.Number == nil || a.Price.Number.Sign() <= 0 {
			return model.ErrInvalidValue
		}
		price, err := a.Price.Convert(model.UnitCurrency, nil)
		if err != nil {
			return err
		}
		e.IssuePrice = &price.Normalized
	}
	return nil
}
