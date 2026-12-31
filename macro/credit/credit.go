// Package credit 从使用者有权处理的人民币融资、信贷与货币供应表读取月度发布值。
// 所有金额统一为人民币元，原始单位、栏名、脚注及各次发布的依据随值保留。
package credit

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Item 标识统计对象。社融、金融机构贷款与货币供应各自独立。
type Item string

const (
	SocialTotal       Item = "afre"
	RealEconomyRMB    Item = "afre_rmb_loans"       // 对实体经济发放的人民币贷款
	RealEconomyFX     Item = "afre_fx_loans_in_rmb" // 发布方折合人民币的外币贷款
	EntrustedLoans    Item = "entrusted_loans"
	TrustLoans        Item = "trust_loans"
	UndiscountedBills Item = "undiscounted_bank_bills"
	CorporateBonds    Item = "corporate_bonds"
	GovernmentBonds   Item = "government_bonds"
	LocalSpecialBonds Item = "local_special_bonds"
	DomesticShares    Item = "nonfinancial_domestic_shares"
	DepositoryABS     Item = "depository_abs"
	LoanWriteOffs     Item = "loan_write_offs"
	OtherResidual     Item = "remaining_financing"   // 来源明确列出且不含已单列项目的余项
	BankLoans         Item = "institution_rmb_loans" // 金融机构人民币各项贷款
	M1                Item = "m1"                    // 狭义货币，2025 年 1 月起有新口径
	M2                Item = "m2"
)

func (i Item) indicator() macro.Indicator {
	switch i {
	case M1, M2:
		return "money_supply"
	case BankLoans:
		return "institution_credit"
	case SocialTotal, RealEconomyRMB, RealEconomyFX, EntrustedLoans, TrustLoans, UndiscountedBills,
		CorporateBonds, GovernmentBonds, LocalSpecialBonds, DomesticShares, DepositoryABS, LoanWriteOffs, OtherResidual:
		return "social_financing"
	}
	return ""
}

// Kind 只接受资料直接列示的数值。同比是期末余额的同比百分值。
type Kind string

const (
	Flow       Kind = "monthly_flow"
	Cumulative Kind = "ytd_flow"
	Stock      Kind = "stock"
	StockYoY   Kind = "stock_yoy"
)

// Key 中 Edition 是统计范围版本，区别于单次发布的 Version。
type Key struct {
	Region, Edition string
	Item            Item
	Kind            Kind
}

func (k Key) series() macro.Key {
	s := macro.Key{Market: model.MarketCN, Region: k.Region, Edition: k.Edition, Code: string(k.Item),
		Indicator: k.Item.indicator(), Seasonal: macro.Unspecified, Frequency: macro.Monthly, Measure: macro.Level}
	switch k.Kind {
	case Flow:
		s.Basis = macro.Current
	case Cumulative:
		s.Basis = macro.YearToDate
	case Stock:
		s.Basis = macro.AtEnd
	case StockYoY:
		s.Basis, s.Measure = macro.AtEnd, macro.YearOnYear
	}
	return s
}

// Query 指定观察期末闭区间。Latest 和 AsOf 二选一。
type Query struct {
	Key
	Ends   model.DateRange
	AsOf   time.Time
	Latest bool
}

// Cell 指向整理后输入的原格。行列均从 1 计，Raw 不做百分号或小数位改写。
type Cell struct {
	Sheet, Member, Axis, RowLabel, Header, Raw, Note string
	Row, Column                                      int
	Unit                                             model.Unit
}

// Point 关联归一后的发布值与原格。
type Point struct {
	macro.Release
	Original Cell
}

// Observation 按同一口径保留当时可见的版本，旧版按发布时间递增。
type Observation struct {
	Key        Key
	Definition macro.Definition
	Period     model.DateRange
	Selected   Point
	Earlier    []Point
}

type cellID struct {
	Key
	end     model.Date
	version string
}

type origin struct {
	cell  Cell
	sheet int
}

// Book 在读取完成后支持并发查询。
type Book struct {
	source        string
	catalog       *macro.Catalog
	cells         map[cellID]origin
	partitions    []Partition
	credit, money bool
}

func (b *Book) lookup(ctx context.Context, q Query) (model.Result[Observation], error) {
	var out model.Result[Observation]
	if b == nil || b.catalog == nil {
		return out, model.ErrInvalidRequest
	}
	r, err := b.catalog.Lookup(ctx, macro.Query{Key: q.series(), Ends: q.Ends, AsOf: q.AsOf, Latest: q.Latest})
	if err != nil && len(r.Failures) == 0 {
		return out, err
	}
	out.Meta, out.Failures, out.Completeness = r.Meta, r.Failures, r.Completeness
	out.Meta.Method = model.MethodFile
	for i := range out.Failures {
		out.Failures[i].Object = q.Item.capability()
	}
	point := func(v macro.Release) Point {
		return Point{Release: v, Original: b.cells[cellID{q.Key, v.End, v.Version}].cell}
	}
	for _, record := range r.Records {
		row := record.Value
		v := Observation{Key: q.Key, Definition: row.Definition, Period: row.Period, Selected: point(row.Selected)}
		for _, old := range row.Earlier {
			v.Earlier = append(v.Earlier, point(old))
		}
		out.Records = append(out.Records, model.Record[Observation]{Value: v})
	}
	return out, nil
}

// Lookup 读取单一统计口径。不完整结果同时报告失败期和可用记录。
func (b *Book) Lookup(ctx context.Context, q Query) (model.Result[Observation], error) {
	r, err := b.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}

// ErrIncomparable 表示无法证明全量、互斥、同版的加总关系。
var ErrIncomparable = errors.New("credit components are not comparable")

// Partition 是资料对完整、互斥的社融分解的明示依据。普通“其中”栏须留空。
type Partition struct {
	Reference string
	Parts     []Item
}

// Comparison 的差额为公布总额减去各分项之和，均以人民币元计。
type Comparison struct {
	Reference       string
	Total           Observation
	Parts           []Observation
	Sum, Difference model.Decimal
}

// Reconcile 核对单个观察期的社融金额。只有同批发布的完整分解才可用。
func (b *Book) Reconcile(ctx context.Context, q Query) (Comparison, error) {
	if q.Item != SocialTotal || q.Kind == StockYoY || q.Ends.Start != q.Ends.End {
		return Comparison{}, ErrIncomparable
	}
	var sheet int
	read := func(i Item) (Observation, error) {
		q.Item = i
		r, err := b.Lookup(ctx, q)
		if err != nil {
			return Observation{}, errors.Join(ErrIncomparable, err)
		}
		if len(r.Records) != 1 {
			return Observation{}, ErrIncomparable
		}
		v := r.Records[0].Value
		n := b.cells[cellID{q.Key, v.Selected.End, v.Selected.Version}].sheet
		if i == SocialTotal {
			sheet = n
		} else if n != sheet {
			return Observation{}, ErrIncomparable
		}
		return v, nil
	}
	total, err := read(SocialTotal)
	if err != nil {
		return Comparison{}, err
	}
	rule := b.partitions[sheet]
	if len(rule.Parts) == 0 {
		return Comparison{}, ErrIncomparable
	}
	out := Comparison{Reference: rule.Reference, Total: total}
	for _, item := range rule.Parts {
		v, err := read(item)
		if err != nil {
			return Comparison{}, err
		}
		out.Parts = append(out.Parts, v)
		out.Sum, err = out.Sum.Add(*v.Selected.Value.Number)
		if err != nil {
			return Comparison{}, err
		}
	}
	out.Difference, err = total.Selected.Value.Number.Sub(out.Sum)
	if err != nil {
		return Comparison{}, err
	}
	return out, nil
}
