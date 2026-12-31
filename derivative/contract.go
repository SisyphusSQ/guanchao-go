// Package derivative 按交易场所、品种和合约有效期查询自有合约规格，
// 用逐品种的实际场次核对原始时刻所属的交易日。
package derivative

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Kind 区分月份合约、没有固定到期月的品种和派生标识。
type Kind string

const (
	Listed     Kind = "listed"     // 有明确合约月份的期货或期权。
	Spot       Kind = "spot"       // 现货。
	Deferred   Kind = "deferred"   // 延期交收。
	Perpetual  Kind = "perpetual"  // 不设到期日的合约。
	Continuous Kind = "continuous" // 来源定义的连续序列，不能作为具体合约使用。
)

// Key 是可比较的合约身份。ID.Code 保存场所的实际代码，Month 独立保存完整的 YYYY-MM。
// 代码重复使用时，禁止只用 ID 作为跨年份的合约键。
type Key struct {
	ID      model.InstrumentID
	Product string
	Month   string `json:",omitempty"`
	Kind    Kind
}

// Contract 保存原始代码与明确的别名、上市日、最后交易日及到期日。
// SessionGroup 指定同品种内有独立场次的合约组，例如最后交易日提前收市的月份。
// Underlying 可记录期权标的。连续标识保留供应商的定义出处，不套用某个月份的交易规则。
type Contract struct {
	Key
	Aliases      []string            `json:",omitempty"`
	SessionGroup string              `json:",omitempty"`
	Listed       model.Date          `json:",omitempty"`
	LastTrading  model.Date          `json:",omitempty"`
	Expiry       model.Date          `json:",omitempty"`
	Underlying   *model.InstrumentID `json:",omitempty"`
	Published    model.Publication
	Reference    string
}

// Rule 是一个具体合约在交易日闭区间 Valid 内的规格，版本公开时间独立于生效日。
// Tick 与 PriceUnit 对应。Multiplier 必须结合 MultiplierUnit 解释，不能默认每手等于一股。
// OpenInterest、Settlement 保留持仓统计和交收口径，来源未说明时留空。
type Rule struct {
	Key
	Valid          model.DateRange
	Published      model.Publication
	Version        string
	Reference      string
	Tick           model.Decimal
	PriceUnit      string
	Currency       model.Currency
	Multiplier     model.Decimal
	MultiplierUnit string
	OpenInterest   string       `json:",omitempty"`
	Settlement     string       `json:",omitempty"`
	Metal          *MetalTerms  `json:",omitempty"` // 仅贵金属现货和延期使用。
	Option         *OptionTerms `json:",omitempty"` // 期权的标的、行权和调整信息。
}

// Specification 同时保留具体合约及其当日适用的规则。
// 派生标识的 Rule 始终为空。具体合约缺规则时保留目录记录，并另报失败。
type Specification struct {
	Contract
	Rule *Rule `json:",omitempty"`
}

var (
	// ErrInactive 表示指定交易日在合约可交易期限之外。
	ErrInactive = fmt.Errorf("contract inactive: %w", model.ErrNotCovered)
	// ErrRuleMissing 表示没有该交易日已生效且已知的规则。
	ErrRuleMissing = fmt.Errorf("missing contract rule: %w", model.ErrNotCovered)
	// ErrRuleConflict 表示同一交易日有互相冲突的可见规则。
	ErrRuleConflict = errors.New("conflicting contract rules")
	// ErrContinuous 表示将连续标识用于要求具体可交易合约的操作。
	ErrContinuous = fmt.Errorf("continuous series has no trading session: %w", model.ErrUnsupported)
)

// ContractError 指明失败的合约及交易日。尚未确定交易日时 Date 为空。
// 短代码歧义时 Key 描述查询条件，Candidates 列出该时点的已知候选。
type ContractError struct {
	Key        Key
	Candidates []Key
	Date       model.Date
	Version    string
	Reason     string
	Err        error
}

// Error 不回显来源原文、标识或停市通知。
func (e *ContractError) Error() string { return "contract evidence unavailable" }

// Unwrap 保留合约、时点或日历的具体原因。
func (e *ContractError) Unwrap() error { return e.Err }

func validMonth(month string) bool {
	return len(month) == 7 && model.Date(month+"-01").Validate() == nil
}

func validKind(k Kind) bool {
	switch k {
	case Listed, Spot, Deferred, Perpetual, Continuous:
		return true
	}
	return false
}

func validAsset(a model.AssetClass) bool {
	return a == model.AssetFuture || a == model.AssetOption || a == model.AssetMetal
}

// Validate 检查完整身份和月份格式，不从短年份猜测年代。
func (k Key) Validate() error {
	if err := k.ID.Validate(); err != nil {
		return err
	}
	if !validAsset(k.ID.Asset) || !validKind(k.Kind) || strings.TrimSpace(k.Product) == "" {
		return model.ErrInvalidRequest
	}
	if k.Kind == Listed {
		if !validMonth(k.Month) || k.ID.Asset == model.AssetMetal {
			return model.ErrInvalidRequest
		}
	} else if k.Month != "" {
		return model.ErrInvalidRequest
	}
	if (k.Kind == Deferred || k.Kind == Spot) && k.ID.Asset != model.AssetMetal {
		return model.ErrInvalidRequest
	}
	return nil
}

func (c Contract) validate() error {
	if err := c.Key.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.Reference) == "" {
		return model.ErrInvalidRequest
	}
	for _, alias := range c.Aliases {
		id := c.ID
		id.Code = alias
		if err := id.Validate(); err != nil {
			return err
		}
	}
	if c.Underlying != nil {
		if err := c.Underlying.Validate(); err != nil {
			return err
		}
	}
	for _, d := range []model.Date{c.Listed, c.LastTrading, c.Expiry} {
		if d != "" && d.Validate() != nil {
			return model.ErrInvalidTime
		}
	}
	if c.Kind == Listed && (c.Listed == "" || c.LastTrading == "" || c.Expiry == "") {
		return model.ErrInvalidTime
	}
	if c.LastTrading != "" && c.LastTrading < c.Listed || c.Expiry != "" && c.Expiry < max(c.Listed, c.LastTrading) {
		return model.ErrInvalidTime
	}
	if c.Kind == Perpetual && c.Expiry != "" {
		return model.ErrInvalidTime
	}
	return nil
}

func (c Contract) active(day model.Date) bool {
	return day >= c.Listed && (c.LastTrading == "" || day <= c.LastTrading) && (c.Expiry == "" || day <= c.Expiry)
}

func (r Rule) validate() error {
	if r.Kind == Continuous {
		return ErrContinuous
	}
	if err := r.Valid.Validate(); err != nil {
		return err
	}
	if err := r.Currency.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(r.Version) == "" || strings.TrimSpace(r.Reference) == "" ||
		strings.TrimSpace(r.MultiplierUnit) == "" || strings.TrimSpace(r.PriceUnit) == "" ||
		r.Tick.Sign() <= 0 || r.Multiplier.Sign() <= 0 {
		return model.ErrInvalidRequest
	}
	if r.Option != nil {
		if err := r.Option.validate(r); err != nil {
			return err
		}
	}
	if r.Metal != nil {
		return r.Metal.validate(r)
	}
	return nil
}

func clonePublication(p model.Publication) model.Publication {
	if p.At != nil {
		v := *p.At
		p.At = &v
	}
	return p
}

func (c Contract) clone() Contract {
	c.Published = clonePublication(c.Published)
	c.Aliases = slices.Clone(c.Aliases)
	if c.Underlying != nil {
		id := *c.Underlying
		c.Underlying = &id
	}
	return c
}

func (r Rule) clone() Rule {
	r.Published = clonePublication(r.Published)
	if r.Option != nil {
		terms := *r.Option
		terms.Target = terms.Target.clone()
		r.Option = &terms
	}
	if r.Metal != nil {
		terms := *r.Metal
		terms.Delivery = slices.Clone(terms.Delivery)
		r.Metal = &terms
	}
	return r
}

// ContractQuery 限定市场、场所、资产、交易日和信息截止时刻。
// Code 是精确本地代码或已登记别名。品种、完整合约月、类型可进一步缩小范围。
type ContractQuery struct {
	Market  model.Market
	Venue   model.Venue
	Asset   model.AssetClass
	Code    string
	Product string
	Month   string
	Kind    Kind
	Date    model.Date
	AsOf    time.Time
}
