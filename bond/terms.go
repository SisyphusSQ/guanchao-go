// Package bond 按市场、发行身份、生效日和信息截止时刻查询自有债券资料。
package bond

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// Key 使用完整交易身份和本次发行标识，避免复用代码或跨场所串券。
type Key struct {
	ID    model.InstrumentID
	Issue string
}

// Validate 检查身份和发行标识，不按代码猜市场。
func (k Key) Validate() error {
	if k.ID.Validate() != nil || k.ID.Asset != model.AssetBond || strings.TrimSpace(k.Issue) == "" || k.Issue != strings.TrimSpace(k.Issue) {
		return model.ErrInvalidInstrumentID
	}
	return nil
}

// Edition 记录生效日、首次披露及可选的这次修订时间。Reference 是资料持有人可回查的依据。
type Edition struct {
	Effective model.Date
	Published model.Publication
	Revised   *model.Publication `json:",omitempty"`
	Version   string
	Reference string
}

func (e Edition) times() model.VersionTimes {
	return model.VersionTimes{Effective: e.Effective, Published: e.Published, Revised: e.Revised}
}

func (e Edition) validate() error {
	if e.Effective.Validate() != nil || strings.TrimSpace(e.Version) == "" || strings.TrimSpace(e.Reference) == "" {
		return model.ErrData
	}
	_, err := model.LatestPublished([]model.VersionTimes{e.times()})
	return err
}

func clone[T any](p *T) *T {
	if p == nil {
		return nil
	}
	x := *p
	return &x
}

func (e Edition) clone() Edition {
	e.Published.At = clone(e.Published.At)
	if e.Revised != nil {
		e.Revised = clone(e.Revised)
		e.Revised.At = clone(e.Revised.At)
	}
	return e
}

// Interest 描述计息方式，不代表已经取得完整的日数和调息约定。
type Interest string

const (
	Fixed         Interest = "fixed"
	Stepped       Interest = "stepped"
	Floating      Interest = "floating"
	ZeroCoupon    Interest = "zero_coupon"
	OtherInterest Interest = "other"
)

func (i Interest) valid() bool {
	switch i {
	case Fixed, Stepped, Floating, ZeroCoupon, OtherInterest:
		return true
	}
	return false
}

// Redemption 只报告有明确依据的本金兑付情况。空值为未核实。
type Redemption string

const (
	Outstanding  Redemption = "outstanding"
	PartlyRepaid Redemption = "partly_repaid"
	Repaid       Redemption = "repaid"
	Overdue      Redemption = "overdue"
)

// Terms 是某一生效版本的独立快照。条款变更和实际支付更新均须携带自己的披露依据。
// Face 为每张的货币主单位金额。Tenor 保存原文，只有已明确月数时才填 Months。
// Schedule 必须保留该版已知的历史和未来日期；不根据 Frequency 或到期日生成。
type Terms struct {
	Key
	Edition
	Issuer           string
	Name             string
	Zone             string // 合同业务日期的 IANA 时区
	Currency         model.Currency
	Face             model.Decimal
	Tenor            string
	Months           int
	Interest         Interest
	AnnualRate       *model.Value `json:",omitempty"`
	Frequency        string
	DayCount         string
	AccrualStart     model.Date `json:",omitempty"`
	Maturity         model.Date `json:",omitempty"`
	Listed           model.Date `json:",omitempty"`
	LastTrade        model.Date `json:",omitempty"`
	Delisted         model.Date `json:",omitempty"`
	Redemption       Redemption
	RedeemedOn       model.Date `json:",omitempty"`
	Notes            string
	Schedule         []Payment
	ScheduleComplete bool
}

func (t Terms) clone() Terms {
	t.Edition = t.Edition.clone()
	if t.AnnualRate != nil {
		t.AnnualRate = clone(t.AnnualRate)
		t.AnnualRate.Number = clone(t.AnnualRate.Number)
	}
	t.Schedule = slices.Clone(t.Schedule)
	for i := range t.Schedule {
		t.Schedule[i].Amount = clone(t.Schedule[i].Amount)
	}
	return t
}

func validDates(dates ...model.Date) bool {
	for _, d := range dates {
		if d != "" && d.Validate() != nil {
			return false
		}
	}
	return true
}

func reversed(a, b model.Date) bool { return a != "" && b != "" && a > b }

func (t Terms) validate() error {
	if err := t.Key.Validate(); err != nil {
		return err
	}
	if err := t.Edition.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(t.Issuer) == "" || strings.TrimSpace(t.Name) == "" || !t.Interest.valid() || t.Months < 0 || t.Months == 0 && strings.TrimSpace(t.Tenor) == "" {
		return model.ErrData
	}
	if strings.TrimSpace(t.Frequency) != t.Frequency {
		return model.ErrData
	}
	if err := t.Currency.Validate(); err != nil {
		return err
	}
	if t.Face.Sign() <= 0 {
		return model.ErrInvalidValue
	}
	if t.AnnualRate != nil {
		if _, err := t.AnnualRate.Convert(model.UnitRatio, nil); err != nil {
			return err
		}
	}
	if !validDates(t.AccrualStart, t.Maturity, t.Listed, t.LastTrade, t.Delisted, t.RedeemedOn) ||
		reversed(t.AccrualStart, t.Maturity) || reversed(t.Listed, t.LastTrade) || reversed(t.Listed, t.Delisted) || reversed(t.LastTrade, t.Delisted) {
		return model.ErrInvalidTime
	}
	release := t.Published
	if t.Revised != nil {
		release = *t.Revised
	}
	known, err := release.DatesIn(t.Zone)
	if err != nil {
		return err
	}
	switch t.Redemption {
	case Repaid:
		if t.RedeemedOn > t.Effective || t.RedeemedOn > known.End {
			return model.ErrInvalidTime
		}
	case "", Outstanding, PartlyRepaid, Overdue:
		if t.RedeemedOn != "" {
			return model.ErrData
		}
	default:
		return model.ErrData
	}
	seen := make(map[string]bool)
	for i, p := range t.Schedule {
		if err := p.validate(t.Effective, known.End); err != nil {
			return fmt.Errorf("payment %d: %w", i, err)
		}
		if seen[p.ID] {
			return model.ErrVersionConflict
		}
		seen[p.ID] = true
	}
	if t.ScheduleComplete && t.Schedule == nil {
		return model.ErrData
	}
	return nil
}

// Book 保存调用方各券独立版本。只读查询不会改变输入。
type Book struct {
	source   string
	versions map[Key][]Terms
	keys     []Key
}

func provenance(source string, m model.Market, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginDerived, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: m, Dates: dates}}
}

func checkSource(source string) error {
	if provenance(source, model.MarketCN, nil).Validate() != nil {
		return model.ErrInvalidRequest
	}
	for _, d := range admission.Builtin().Entries() {
		if strings.EqualFold(d.Source, source) {
			return model.ErrUnsupported
		}
	}
	return nil
}

// NewBook 复制自有条款。单券内的版本号必须能唯一定位一份完整快照。
func NewBook(source string, rows []Terms) (*Book, error) {
	if err := checkSource(source); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	b := &Book{source: source, versions: make(map[Key][]Terms)}
	for i, t := range rows {
		if err := t.validate(); err != nil {
			return nil, fmt.Errorf("terms %d: %w", i, model.NewError(model.ErrData, err))
		}
		group := b.versions[t.Key]
		if len(group) == 0 {
			b.keys = append(b.keys, t.Key)
		}
		if slices.ContainsFunc(group, func(prev Terms) bool { return prev.Version == t.Version }) {
			return nil, model.NewError(model.ErrData, model.ErrVersionConflict)
		}
		b.versions[t.Key] = append(group, t.clone())
	}
	for _, group := range b.versions {
		slices.SortStableFunc(group, func(a, b Terms) int { return strings.Compare(string(b.Effective), string(a.Effective)) })
	}
	return b, nil
}

// ErrHistory 表示修订已指明有过公开版本，该历史版本却未留存。
var ErrHistory = errors.New("missing historical bond terms")
