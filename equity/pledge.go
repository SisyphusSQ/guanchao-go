package equity

import (
	"context"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// PledgeAction 区分质押操作和汇总快照。
type PledgeAction string

const (
	PledgeOpened   PledgeAction = "opened"   // 原始质押登记。
	PledgeReleased PledgeAction = "released" // 本次解押，是否全部解除以合同余额为准。
	PledgeAmended  PledgeAction = "amended"  // 合同变更，余额以变更后披露为准。
	PledgeSnapshot PledgeAction = "snapshot" // 仅有汇总存量。
)

// PledgeScope 标识累计质押统计的对象。
type PledgeScope string

const (
	HolderPledges PledgeScope = "holder" // 该股东全部质押。
	IssuerPledges PledgeScope = "issuer" // 发行人全部股东质押。
)

// PledgeBalance 是持有人或发行人在统计日的累计存量，不作为单笔合同的余额。
// Count 是质押笔数。MarketValue 是来源直接给出的市值，不能作为融资金额。
type PledgeBalance struct {
	Scope       PledgeScope
	Count       *int64       `json:",omitempty"`
	Shares      *model.Value `json:",omitempty"`
	MarketValue *model.Value `json:",omitempty"`
	Ratios      []Proportion `json:",omitempty"`
}

// Pledge 使用 PlanID 标识有对应依据的原合同或独立披露组。
// Previous 指向同合同上一次操作的 RecordID，不能确认关联时留空。
// Movement 是本次登记或解除的正向股数，Remaining 是明示的本合同剩余股数。
// Balance 另存汇总存量。Frequency 保留披露频率，例如周度或按事件。
type Pledge struct {
	Notice
	Holder    Holder
	Pledgee   string `json:",omitempty"`
	Action    PledgeAction
	Previous  string         `json:",omitempty"`
	Due       model.Date     `json:",omitempty"`
	Frequency string         `json:",omitempty"`
	Movement  *model.Value   `json:",omitempty"`
	Ratios    []Proportion   `json:",omitempty"`
	Remaining *model.Value   `json:",omitempty"`
	Balance   *PledgeBalance `json:",omitempty"`
}

// PledgePosition 保留公告原值。ContractShares 为可复核的本合同操作后余额，单位为股。
// 未披露且没有完整关联证据时留空。Base 给出本次操作所核对的前一项。
type PledgePosition struct {
	Pledge
	ContractShares *model.Value `json:",omitempty"`
	Base           *Notice      `json:",omitempty"`
}

func (r Pledge) withCollected(t model.Instant) Pledge { r.Collected = t; return r }

func (p Pledge) holderID() string { return p.Holder.ID }
func (p Pledge) planned() bool    { return false }

func (p Pledge) clone() Pledge {
	p.Disclosure = p.Disclosure.clone()
	p.Movement = valueCopy(p.Movement)
	p.Remaining = valueCopy(p.Remaining)
	p.Ratios = copyRatios(p.Ratios)
	if p.Balance != nil {
		b := *p.Balance
		b.Count = copyOf(b.Count)
		b.Shares = valueCopy(b.Shares)
		b.MarketValue = valueCopy(b.MarketValue)
		b.Ratios = copyRatios(b.Ratios)
		p.Balance = &b
	}
	return p
}

func (p Pledge) validate() error {
	if err := p.Notice.validate(); err != nil {
		return err
	}
	if p.Withdrawn {
		if p.Movement != nil || p.Remaining != nil || p.Balance != nil || len(p.Ratios) != 0 {
			return model.ErrInvalidRequest
		}
		return nil
	}
	if p.Due != "" && p.Due.Validate() != nil {
		return model.ErrInvalidTime
	}
	switch p.Action {
	case PledgeOpened:
		if p.Previous != "" {
			return model.ErrInvalidRequest
		}
	case PledgeReleased:
	case PledgeAmended:
		if p.Movement != nil {
			return model.ErrInvalidRequest
		}
	case PledgeSnapshot:
		if p.Previous != "" || p.Movement != nil || p.Remaining != nil || p.Balance == nil || strings.TrimSpace(p.Frequency) == "" {
			return model.ErrInvalidRequest
		}
	default:
		return model.ErrInvalidRequest
	}
	if _, err := measure(p.Movement, model.UnitShare); err != nil {
		return err
	}
	if _, err := measure(p.Remaining, model.UnitShare); err != nil {
		return err
	}
	if err := checkRatios(p.Ratios); err != nil {
		return err
	}
	if b := p.Balance; b != nil {
		if b.Scope != IssuerPledges && b.Scope != HolderPledges || b.Count != nil && *b.Count < 0 {
			return model.ErrInvalidRequest
		}
		if _, err := measure(b.Shares, model.UnitShare); err != nil {
			return err
		}
		if _, err := measure(b.MarketValue, model.UnitCurrency); err != nil {
			return err
		}
		return checkRatios(b.Ratios)
	}
	return nil
}

func (p Pledge) balance(prev *model.Value) (*model.Value, error) {
	stated, err := measure(p.Remaining, model.UnitShare)
	if err != nil {
		return nil, err
	}
	var computed *model.Value
	switch p.Action {
	case PledgeOpened:
		computed, err = measure(p.Movement, model.UnitShare)
	case PledgeReleased:
		if prev != nil && stated != nil && stated.Number.Cmp(*prev.Number) > 0 {
			return nil, ErrShareBalance
		}
		if prev != nil && p.Movement != nil && p.Movement.Number != nil {
			computed, err = increase(p.Movement, prev, model.UnitShare)
		}
	}
	if err != nil {
		return nil, err
	}
	if computed == nil {
		return stated, nil
	}
	if stated != nil && stated.Number.Cmp(*computed.Number) != 0 {
		return nil, ErrShareBalance
	}
	return computed, nil
}

// 先解析显式前序，再计算余额。同日解除可以排在登记记录之前，不能依赖输入或编号顺序。
type contractStep struct {
	item     PledgePosition
	prev     *contractStep
	holder   string
	used     int
	resolved bool
	err      error
}

func (s *contractStep) resolve() error {
	if s.resolved {
		return s.err
	}
	s.resolved = true
	s.err = ErrPlanConflict // 回溯时再次到达本节点即为环。
	p := &s.item
	s.holder = p.Holder.ID
	var base *model.Value
	if p.Previous != "" {
		if s.prev == nil {
			s.err = model.ErrNotCovered
			return s.err
		}
		prev := s.prev.item.Pledge
		if s.prev.used > 1 || prev.Action == PledgeSnapshot || prev.Cutoff > p.Cutoff {
			return s.err
		}
		if err := s.prev.resolve(); err != nil {
			s.err = err
			return err
		}
		// 只用于检出跨主体冲突，不向匿名披露填入推测身份。
		if s.holder == "" {
			s.holder = s.prev.holder
		} else if s.prev.holder != "" && s.prev.holder != s.holder {
			return s.err
		}
		n := prev.Notice
		n.Disclosure = n.Disclosure.clone()
		p.Base = &n
		base = s.prev.item.ContractShares
	}
	p.ContractShares, s.err = p.balance(base)
	return s.err
}

// Pledges 只返回区间内实际披露的事件或快照。解除和变更只沿同合同明确的前序关系核对。
// 不按名称、质权人或相同股数推测合同，不在未披露的日期填充余额。
func (b *OwnershipBook) Pledges(ctx context.Context, q OwnershipQuery) (model.Result[PledgePosition], error) {
	var out model.Result[PledgePosition]
	if q.View == PlanNotices {
		return out, model.ErrInvalidRequest
	}
	rows, err := selectNotices(ctx, b.source, b.pledges, q, &out, nil)
	if err != nil {
		return out, err
	}
	if q.View == NoticeHistory {
		for _, p := range rows {
			appendOwnership(&out, PledgePosition{Pledge: p}, false)
		}
		return finish(out)
	}
	byKey := make(map[noticeKey]*contractStep, len(rows))
	for _, p := range rows {
		byKey[noticeKey{p.PlanID, p.RecordID}] = &contractStep{item: PledgePosition{Pledge: p}}
	}
	for key, s := range byKey {
		if s.item.Previous != "" {
			s.prev = byKey[noticeKey{key.plan, s.item.Previous}]
			if s.prev != nil {
				s.prev.used++
			}
		}
	}
	for _, p := range rows {
		if p.Cutoff < q.Dates.Start {
			continue
		}
		step := byKey[noticeKey{p.PlanID, p.RecordID}]
		if err := step.resolve(); err != nil {
			reportFailure(&out, q.ID, p.failure(err))
		}
		appendOwnership(&out, step.item, step.item.ContractShares != nil)
	}
	return finish(out)
}
