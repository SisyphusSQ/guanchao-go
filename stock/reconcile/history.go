package reconcile

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// ScopeMatch 描述两份资料在同一窗口内纳入的价格或成交范围。
// 数值相等不能证明统计范围相同。
type ScopeMatch string

const (
	UnknownScope   ScopeMatch = "" // 未知时只列诊断差值，不计入已核实的相等或实差。
	SameScope      ScopeMatch = "same"
	DifferentScope ScopeMatch = "different" // 已知不同，不作数值相减。
)

// Terms 为调用者独立核实的时段和成交范围。Reference 只填公开依据编号。
// IndependentReference 另证两条底层资料独立，缺省不从不同适配器名称推断独立。
type Terms struct {
	Prices, Trading      ScopeMatch
	Reference            string
	IndependentReference string
}

// HistorySource 同时保留原始资料和输出口径。From 与目标周期相同表示原生输入。
type HistorySource struct {
	Input, Output      model.Provenance
	From               stock.Period
	Completeness       model.Completeness
	Failures           []model.Failure
	Duplicates         int
	Conflicts, Pending []stock.Window
	Gaps               []stock.BarGap
}

// Sample 只读借用原始输入。Bar 保留来源精度、计量单位、价格、状态和版本，
// Meta 记录实际出处，聚合时保留 Inputs 供本地核实逐条来源。
type Sample struct {
	Meta    model.Provenance
	Version string
	Status  stock.BarStatus
	Bar     stock.DailyBar                 `json:"-"`
	Inputs  []model.Record[stock.BarInput] `json:"-"`
}

// Delta 是左减右的精确归一差。没有范围证据时，Value 即使为零也只表示数值现象。
// 原始价量及差额不自动序列化。
type Delta struct {
	Field string
	Scope ScopeMatch
	Value *model.Decimal `json:"-"`
}

// WindowPair 对齐同一证券、同一实际时间段的两条记录，保留不可比原因。
// 缺行、来源失败、冲突或周期未完成时不挑选或补齐价格。
type WindowPair struct {
	Window          stock.Window
	CalendarVersion string `json:",omitempty"`
	Left, Right     *Sample
	Deltas          []Delta
	Issue           error `json:"-"`
}

// History 汇总价格和量额的核实结果。Equal、Different 只计统计范围已证的字段。
// Unconfirmed 包括未证同口径及已知范围不同的字段。Skipped 指无法比较的窗口数。
type History struct {
	ID                                     model.InstrumentID
	CalendarAsOf                           time.Time `json:",omitzero"`
	Period                                 stock.Period
	Terms                                  Terms `json:"-"`
	Left, Right                            HistorySource
	SameSource, Independent                bool
	Pairs                                  []WindowPair
	Equal, Different, Unconfirmed, Skipped int
}

func (h *History) validate() error {
	h.SameSource = h.Left.Input.Source == h.Right.Input.Source
	h.Independent = strings.TrimSpace(h.Terms.IndependentReference) != ""
	if h.SameSource && h.Independent || strings.TrimSpace(h.Terms.Reference) == "" {
		return model.ErrInvalidRequest
	}
	for _, v := range []ScopeMatch{h.Terms.Prices, h.Terms.Trading} {
		if v != UnknownScope && v != SameScope && v != DifferentScope {
			return model.ErrInvalidRequest
		}
	}
	return nil
}

func (s HistorySource) missing() bool {
	return len(s.Gaps)+len(s.Pending)+len(s.Conflicts) > 0
}

func (h *History) finish(left, right error) (History, error) {
	if err := h.validate(); err != nil {
		return History{}, err
	}
	for i := range h.Pairs {
		pair := &h.Pairs[i]
		if pair.Issue == nil {
			pair.Issue = pair.compare(h.Terms)
		}
		if pair.Issue != nil {
			h.Skipped++
			continue
		}
		for _, d := range pair.Deltas {
			switch {
			case d.Scope != SameScope:
				h.Unconfirmed++
			case d.Value.Sign() != 0:
				h.Different++
			default:
				h.Equal++
			}
		}
	}
	if h.Equal == 0 || h.Skipped+h.Unconfirmed+h.Different > 0 || h.Left.missing() || h.Right.missing() || left != nil || right != nil {
		return *h, errors.Join(ErrUnresolved, left, right)
	}
	return *h, nil
}

func sample(b stock.DailyBar, meta model.Provenance) *Sample {
	return &Sample{Version: b.Version, Status: b.Status, Bar: b, Meta: meta}
}

func collected(meta model.Provenance, day model.Date, end time.Time) bool {
	if meta.Collected == nil {
		return false
	}
	when := meta.Collected.Time()
	date, err := model.DateAt(when, zone)
	return err == nil && date >= day && !when.Before(end) && !when.After(time.Now())
}

// 输入行可单独声明出处。只在该行没有 Meta 时使用批次时间，
// 并按这一根的结束边界核对，不能拿合成窗口的收盘时刻要求所有输入。
func (s *Sample) observed(window stock.Window) bool {
	if len(s.Inputs) == 0 {
		return collected(s.Meta, s.Bar.Date, time.Time{})
	}
	for _, r := range s.Inputs {
		meta := s.Meta
		if r.Meta != nil {
			meta = *r.Meta
		}
		v := r.Value
		var end time.Time
		if v.At != nil {
			end = v.At.Time()
			if v.Label == stock.StartLabel {
				span, err := time.ParseDuration(string(v.Period))
				if err != nil || span <= 0 {
					return false
				}
				end = end.Add(span)
				if w := window.Times; w != nil && end.After(w.End) {
					end = w.End // 场次尾段可短于名义周期
				}
			}
		}
		if !collected(meta, v.Date, end) {
			return false
		}
	}
	return true
}

func (s *Sample) validate(window stock.Window) error {
	if s == nil {
		return model.ErrNotCovered
	}
	b := s.Bar
	if b.Version == "" || s.Meta.Validate() != nil || s.Meta.Origin != model.OriginRaw {
		return model.ErrInvalidResult
	}
	if !s.observed(window) {
		return model.ErrTimeUncertain
	}
	in := stock.DailyInput{ID: b.ID, Date: b.Date, Version: b.Version, Status: b.Status, Basis: b.Basis,
		Open: b.Open.Source, High: b.High.Source, Low: b.Low.Source, Close: b.Close.Source,
		Volume: b.Volume.Source, Lot: b.Volume.Spec, Amount: b.Amount.Source}
	normalized, err := stock.NormalizeDaily(in)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(values(normalized), values(b)) {
		return model.ErrInvalidResult
	}
	return nil
}

func (p *WindowPair) compare(t Terms) error {
	if err := errors.Join(p.Left.validate(p.Window), p.Right.validate(p.Window)); err != nil {
		return err
	}
	a, b := values(p.Left.Bar), values(p.Right.Bar)
	fields := make([]Delta, 0, len(names))
	for i, name := range names {
		match := t.Prices
		if name == "volume" || name == "amount" {
			match = t.Trading
		}
		d := Delta{Field: name, Scope: match}
		if match != DifferentScope {
			x, y := a[i].Normalized, b[i].Normalized
			if x.Currency != y.Currency || x.Unit != y.Unit {
				return model.ErrUnitMismatch
			}
			n, err := x.Number.Sub(*y.Number)
			if err != nil {
				return err
			}
			d.Value = &n
		}
		fields = append(fields, d)
	}
	p.Deltas = fields
	return nil
}

// String 只打印计数，保留原价、输入和差额供调用者本地读取。
func (h History) String() string {
	return fmt.Sprintf("period=%s same_source=%t independent=%t pairs=%d skipped=%d equal=%d different=%d unconfirmed=%d", h.Period, h.SameSource, h.Independent, len(h.Pairs), h.Skipped, h.Equal, h.Different, h.Unconfirmed)
}

// GoString 避免调试时展开只读输入。
func (h History) GoString() string { return h.String() }
