package equity

import (
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ShareClass 区分同一发行人的股份类别。
type ShareClass string

const (
	AShare ShareClass = "A" // 境内上市人民币普通股。
	BShare ShareClass = "B" // 境内上市外资股。
)

// FloatScope 指明来源对本类股份中流通部分的定义。
type FloatScope string

const (
	Unrestricted     FloatScope = "unrestricted"       // 无限售条件股份，高管锁定股归入限售。
	WithOfficerLocks FloatScope = "with_officer_locks" // 来源明确将高管锁定股计入流通一侧。
	FreeFloat        FloatScope = "free_float"         // 来源另有明确自由流通定义，只取其直接披露量。
)

// CapitalMode 决定数量字段代表当日余额还是当日净变动。
type CapitalMode string

const (
	Snapshot  CapitalMode = "snapshot"  // 已含本日全部变动的股本余额。
	Delta     CapitalMode = "delta"     // 独立事件对四个数量的实际净影响，可正可负。
	Withdrawn CapitalMode = "withdrawn" // 撤回此前错误记录，不参与计算。
)

// ShareCounts 同时保留公司总股本、本类股本、本类流通股和本类限售股。
// 数量可用股或万股，净变动项没有变化也须显式给零。
type ShareCounts struct {
	Total       model.Value
	ClassTotal  model.Value
	Circulating model.Value
	Restricted  model.Value
}

// CapitalChange 是一版股本快照或已实施的变动，PlanID 在同证券、类别、范围内标识一个事实。
// 解禁净变动沿用解禁批次号。Through 可限制快照作为回放起点的最后日期，含当日。
// 撤回时填写被撤回的原日期和数量，保留版本关系。
type CapitalChange struct {
	Disclosure
	Class     ShareClass
	Scope     FloatScope
	Mode      CapitalMode
	Effective model.Date `json:",omitempty"`
	Through   model.Date `json:",omitempty"`
	Reason    string
	ShareCounts
}

// ShareQuery 以 Date 指定上海当地股本日期，以 AsOf 指定可使用的公开信息截止时刻。
type ShareQuery struct {
	ID    model.InstrumentID
	Date  model.Date
	AsOf  time.Time
	Class ShareClass
	Scope FloatScope
}

// Shares 返回单位为股的历史余额。Effective 是最近一次纳入计算的业务日。
// Evidence 从最近快照开始，保留各版原始单位和出处。同日净变动已在快照内，仅供核对。
type Shares struct {
	ShareQuery
	ShareCounts
	Effective model.Date
	Evidence  []CapitalChange
}

type capitalKey struct {
	id    model.InstrumentID
	class ShareClass
	scope FloatScope
}

type unlockKey struct {
	id    model.InstrumentID
	class ShareClass
}

// CapitalBook 保存调用方自有股本与解禁披露的独立副本。构造完成后可并发查询。
type CapitalBook struct {
	source  string
	changes map[capitalKey]map[string][]CapitalChange
	unlocks map[unlockKey]map[string][]Unlock
}

// ErrShareBalance 表示股本余额为负、分类无法勾稽或同日快照冲突。
var ErrShareBalance = errors.New("inconsistent share balances")

func (c ShareClass) valid() bool { return c == AShare || c == BShare }

func (s FloatScope) valid() bool {
	return s == Unrestricted || s == WithOfficerLocks || s == FreeFloat
}

func (c *ShareCounts) fields() [4]*model.Value {
	return [4]*model.Value{&c.Total, &c.ClassTotal, &c.Circulating, &c.Restricted}
}

func (c CapitalChange) clone() CapitalChange {
	c.Disclosure = c.Disclosure.clone()
	for _, v := range c.fields() {
		v.Number = copyOf(v.Number)
	}
	return c
}

func checkUnit(v model.Value) error {
	if err := v.Validate(); err != nil {
		return err
	}
	if v.Unit != model.UnitShare && v.Unit != model.UnitTenThousandShares {
		return model.ErrUnitMismatch
	}
	return nil
}

func asShares(v model.Value) (model.Value, error) {
	if v.Number == nil {
		return model.Value{}, model.ErrNotCovered
	}
	c, err := v.Convert(model.UnitShare, nil)
	if err != nil {
		return model.Value{}, err
	}
	n, err := c.Normalized.Number.Round(0, model.RoundExact)
	if err != nil {
		return model.Value{}, err
	}
	return model.Value{Unit: model.UnitShare, Number: &n}, nil
}

func (c CapitalChange) validate() error {
	if err := c.Disclosure.validate(); err != nil {
		return err
	}
	if !c.Class.valid() || !c.Scope.valid() || strings.TrimSpace(c.Reason) == "" {
		return model.ErrInvalidRequest
	}
	switch c.Mode {
	case Snapshot, Delta:
	case Withdrawn:
		if c.Replaces == "" {
			return model.ErrInvalidRequest
		}
	default:
		return model.ErrInvalidRequest
	}
	if c.Effective.Validate() != nil {
		return model.ErrInvalidRequest
	}
	if c.Through != "" && (c.Mode != Snapshot || c.Through.Validate() != nil || c.Through < c.Effective) {
		return model.ErrInvalidRequest
	}
	for _, v := range c.fields() {
		if err := checkUnit(*v); err != nil {
			return err
		}
	}
	return nil
}

// NewCapitalBook 接受完整快照、净变动和解禁披露。两类资料至少提供一种。
// 同一事实修订时使用 Replaces，不按公司、方案文字或数量猜测重复关系。
func NewCapitalBook(source string, changes []CapitalChange, unlocks []Unlock) (*CapitalBook, error) {
	if len(changes) == 0 && len(unlocks) == 0 {
		return nil, model.ErrInvalidRequest
	}
	if err := provenance(source, model.InstrumentID{Market: model.MarketCN}, nil).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	b := &CapitalBook{source: source, changes: make(map[capitalKey]map[string][]CapitalChange),
		unlocks: make(map[unlockKey]map[string][]Unlock)}
	for _, c := range changes {
		if err := c.validate(); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		key := capitalKey{c.ID, c.Class, c.Scope}
		if b.changes[key] == nil {
			b.changes[key] = make(map[string][]CapitalChange)
		}
		b.changes[key][c.PlanID] = append(b.changes[key][c.PlanID], c.clone())
	}
	for _, u := range unlocks {
		if err := u.validate(); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		key := unlockKey{u.ID, u.Class}
		if b.unlocks[key] == nil {
			b.unlocks[key] = make(map[string][]Unlock)
		}
		b.unlocks[key][u.PlanID] = append(b.unlocks[key][u.PlanID], u.clone())
	}
	return b, nil
}
