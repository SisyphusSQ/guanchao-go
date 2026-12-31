package finance

import (
	"errors"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Indicator 区分指标定义。相同名称的加权、简单平均和稀释口径不能互换。
type Indicator string

const (
	BasicEPS     Indicator = "basic_eps"      // 基本每股收益。
	DilutedEPS   Indicator = "diluted_eps"    // 稀释每股收益，只保留披露值。
	WeightedROE  Indicator = "weighted_roe"   // 加权平均净资产收益率。
	MeanROE      Indicator = "mean_roe"       // 归母净利润除以期初期末归母净资产的算术平均。
	GrossMargin  Indicator = "gross_margin"   // 营业收入扣营业成本后的毛利率。
	NetMargin    Indicator = "net_margin"     // 净利润占营业收入的比率。
	DebtRatio    Indicator = "debt_ratio"     // 期末负债合计占资产总计的比率。
	CashMargin   Indicator = "cash_margin"    // 经营活动净现金流占营业收入的比率。
	CashToProfit Indicator = "cash_to_profit" // 经营活动净现金流与净利润的比率。
)

// Per 对每股指标返回股，其他指标返回空值。每股金额和总额不能直接相加。
func (i Indicator) Per() model.Unit {
	if i == BasicEPS || i == DilutedEPS {
		return model.UnitShare
	}
	return ""
}

func (i Indicator) valid() bool {
	switch i {
	case BasicEPS, DilutedEPS, WeightedROE, MeanROE, GrossMargin, NetMargin, DebtRatio, CashMargin, CashToProfit:
		return true
	}
	return false
}

// Stage 是公司披露类别，三种材料分别保留可知版本。
type Stage string

const (
	Guidance Stage = "guidance" // 公司业绩预告及其修正。
	Flash    Stage = "flash"    // 业绩快报及其修正。
	Formal   Stage = "formal"   // 正式报告实际列示的项目。
)

// Band 表达单点、单侧或双侧区间。Point 与上下界互斥，nil 边界表示未给出。
// 上下界按带符号数值从小到大填写。明确缺失的单点可用 model.Value.Missing。
type Band struct {
	Point *model.Value `json:",omitempty"`
	Lower *model.Value `json:",omitempty"`
	Upper *model.Value `json:",omitempty"`
}

// ComparisonPeriod 只保存原披露用于比较的实际范围与金额或比率。
type ComparisonPeriod struct {
	Period model.DateRange
	Value  model.Value
}

// Figure 是一项公司披露。Account 和 Indicator 二选一，Label 保留原字段。
// Basis 说明扣非等额外口径，Direction 和 Reason 原样保留公司给出的变动性质及原因。
// Change 为公司直接披露的变化比率，不从缺失的区间中推算。
type Figure struct {
	Account   Account   `json:",omitempty"`
	Indicator Indicator `json:",omitempty"`
	Label     string
	Basis     string `json:",omitempty"`
	Value     Band
	Prior     *ComparisonPeriod `json:",omitempty"`
	Change    *Band             `json:",omitempty"`
	Direction string            `json:",omitempty"`
	Reason    string            `json:",omitempty"`
}

// Notice 是一份完整的可用披露版本，按阶段独立编号。更正时保留原版本。
// Published 是本版实际公开证据，不能填写报告期末、预约披露日或下载时间。
type Notice struct {
	Report    ReportKey
	Stage     Stage
	Version   string
	Replaces  string `json:",omitempty"`
	Reference string
	Published model.Publication
	Figures   []Figure
	// Withdrawn 指明当版明确撤回上一版本，保留本次撤回的公告依据，不沿用旧数值。
	Withdrawn bool `json:",omitempty"`
}

// ErrInvalidDisclosure 表示披露类别、数值区间与口径不能一致解释。
var ErrInvalidDisclosure = errors.New("inconsistent earnings disclosure")

func cloneValue(v *model.Value) *model.Value {
	if v == nil {
		return nil
	}
	copy := *v
	if v.Number != nil {
		n := *v.Number
		copy.Number = &n
	}
	return &copy
}

func (b Band) clone() Band {
	return Band{Point: cloneValue(b.Point), Lower: cloneValue(b.Lower), Upper: cloneValue(b.Upper)}
}

func (n Notice) clone() Notice {
	if n.Published.At != nil {
		at := *n.Published.At
		n.Published.At = &at
	}
	n.Figures = slices.Clone(n.Figures)
	for i, item := range n.Figures {
		item.Value = item.Value.clone()
		if item.Prior != nil {
			prior := *item.Prior
			prior.Value = *cloneValue(&prior.Value)
			item.Prior = &prior
		}
		if item.Change != nil {
			delta := item.Change.clone()
			item.Change = &delta
		}
		n.Figures[i] = item
	}
	return n
}

// 区间必须能用同一量纲解释。原始单位各自保留，只为比较边界做换算。
func (b Band) validate(allowBounds bool, currency model.Currency) error {
	if b.Point != nil {
		if b.Lower != nil || b.Upper != nil {
			return ErrInvalidDisclosure
		}
	} else if !allowBounds || b.Lower == nil && b.Upper == nil {
		return ErrInvalidDisclosure
	}
	target := model.UnitCurrency
	if currency == "" {
		target = model.UnitRatio
	}
	var low *model.Decimal
	for _, v := range []*model.Value{b.Point, b.Lower, b.Upper} {
		if v == nil {
			continue
		}
		if v.Currency != currency {
			return model.ErrInvalidCurrency
		}
		if b.Point == nil && v.Number == nil {
			return ErrInvalidDisclosure
		}
		conv, err := v.Convert(target, nil)
		if err != nil {
			return err
		}
		n := conv.Normalized.Number
		if low != nil && n.Cmp(*low) < 0 {
			return ErrInvalidDisclosure
		}
		low = n
	}
	return nil
}

func (f Figure) validate(report ReportKey, stage Stage) error {
	if strings.TrimSpace(f.Label) == "" || (f.Account == "") == (f.Indicator == "") {
		return ErrInvalidDisclosure
	}
	currency := report.Currency
	if f.Indicator != "" {
		if !f.Indicator.valid() {
			return ErrInvalidDisclosure
		}
		if f.Indicator.Per() == "" {
			currency = ""
		}
	} else if f.Account.Kind() == "" {
		return ErrUnmapped
	}
	if err := f.Value.validate(stage == Guidance, currency); err != nil {
		return err
	}
	if f.Prior != nil {
		if f.Prior.Period.Validate() != nil || f.Prior.Period.End >= report.Period.End {
			return ErrIncomparable
		}
		if err := (Band{Point: &f.Prior.Value}).validate(false, currency); err != nil {
			return err
		}
	}
	if f.Change != nil {
		return f.Change.validate(stage == Guidance, "")
	}
	return nil
}
