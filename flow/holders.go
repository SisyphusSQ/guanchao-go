package flow

import (
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// HolderTable 分开索引户数、主要股东和独立的机构持仓披露。
type HolderTable string

const (
	HolderCounts        HolderTable = "counts"
	MajorHolders        HolderTable = "major"
	InstitutionHoldings HolderTable = "institutions"
)

// SharePool 是一组确定的股份。Class 为有出处的股类编号。
// Unrestricted 为真时仅含该类无限售条件股份，否则含该类全部股份。
type SharePool struct {
	Class        string
	Unrestricted bool
}

// HolderScope 限定统计对象、比例分母或户均所用的股本和样本定义。
// Method 须区分合并账户、出借处理、名义持有与实际受益等不同口径。
// Basis 留空表示无法确认基准，不能由名单推算。
type HolderScope struct {
	Shares, Basis SharePool
	Method        string
}

// HolderRequest 是某一季末同口径的原始版本查询。
type HolderRequest struct {
	ID    model.InstrumentID
	Date  model.Date
	Table HolderTable
	Scope HolderScope
}

// HolderQuery 在同一个信息截止时点分别重放本季和紧邻上季。
type HolderQuery struct {
	HolderRequest
	AsOf time.Time
}

// Holding 是原表明示的一个主体或账户，Kind 保留原分类，Rank 为零表示没有排名。
// Subject.ID 只用可跨期复核的稳定标识，不能从名称、排名或股数生成。
// Nominee 表示名义持有人，不展开受益人。
type Holding struct {
	Subject       equity.Holder
	Kind          string
	Nominee       bool
	Rank          int
	Shares, Ratio *model.Value
}

// HolderEdition 是一份版本在同一口径下的完整快照或明确标记的节选。
// Reference 为可回查的公开资料编号。更正只替换同表同口径，Published 为本次实际公布时间。
// Count 单位为户。Capital 是 Basis 对应的已披露股本。
// Depth 为原榜前 N 名，零表示非排名或深度不明。Complete 须覆盖全部声明样本及并列项。
type HolderEdition struct {
	HolderRequest
	Version, Replaces, Reference string
	Published                    model.Publication
	Count                        *int64
	Capital                      *model.Value
	Depth                        int
	Complete                     bool
	Positions                    []Holding
}

func (e HolderEdition) clone() HolderEdition {
	e.Published.At = copyOf(e.Published.At)
	e.Count = copyOf(e.Count)
	e.Capital = copyValue(e.Capital)
	e.Positions = slices.Clone(e.Positions)
	for i, p := range e.Positions {
		e.Positions[i].Shares = copyValue(p.Shares)
		e.Positions[i].Ratio = copyValue(p.Ratio)
	}
	return e
}

// HolderStatus 区分当时尚未公开、来源无历史、已选版和存在错误。
type HolderStatus string

const (
	HolderUnpublished HolderStatus = "unpublished"
	HolderUnavailable HolderStatus = "unavailable"
	HolderPublished   HolderStatus = "published"
	HolderFailed      HolderStatus = "failed"
)

// ErrHolderConflict 表示版本分叉、同版冲突或更正次序矛盾。
var ErrHolderConflict = errors.New("conflicting holder disclosures")

// HolderPosition 并列保存原表、归一股数、实报比例和由股数与基准股本复算的比例。
type HolderPosition struct {
	Raw             Holding
	Shares, Ratio   *model.Conversion
	CalculatedRatio *model.Decimal
}

// HolderPeriod 的 History 按实际公开顺序保留选中版之前的可见版本。
// MissingOriginal 表示最早可见版本仍指向缺失的旧版。
// Average 为同范围股本除以户数所得股/户，Positions 保留披露顺序。
type HolderPeriod struct {
	Date            model.Date `json:",omitempty"`
	Status          HolderStatus
	History         []model.Record[HolderEdition]
	MissingOriginal bool
	Selected        *model.Record[HolderEdition]
	Capital         *model.Conversion
	Average         *model.Decimal
	Positions       []HolderPosition
}

// ListingStatus 只说明两个统计点的可核对事实。
type ListingStatus string

const (
	HoldingIncreased  ListingStatus = "increased"
	HoldingReduced    ListingStatus = "reduced"
	HoldingUnchanged  ListingStatus = "unchanged"
	HoldingMatched    ListingStatus = "matched" // 已匹配，股数不全。
	NewlyListed       ListingStatus = "newly_listed"
	NoLongerListed    ListingStatus = "no_longer_listed"
	HoldingUnresolved ListingStatus = "unresolved"
)

// PositionChange 的一侧为空只表示缺行或无法匹配，不能补成零。
// ShareDelta 单位为股，RatioDelta 是实报小数比例之差。
type PositionChange struct {
	Before, After          *HolderPosition
	Status                 ListingStatus
	ShareDelta, RatioDelta *model.Decimal
}

// HolderReport 将两次历史选版与本地计算分开。户数变化为户，增长率为小数比例。
type HolderReport struct {
	Query             HolderQuery
	Current, Previous HolderPeriod
	CountDelta        *int64
	CountGrowth       *model.Decimal
	Changes           []PositionChange
}
