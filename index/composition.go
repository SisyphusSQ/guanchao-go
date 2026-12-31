package index

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// SecurityCode 保留原码和用于历史目录消歧的范围。Provider 为空时按本地代码匹配。
// CodeDay 可指明文件中旧代码的有效日期，默认取成分生效首日或权重日。
type SecurityCode struct {
	Market   model.Market
	Venue    model.Venue
	Asset    model.AssetClass
	Code     string
	Provider string
	CodeDay  model.Date `json:",omitempty"`
}

// FileInfo 是一份名单、变更或权重文件的证据。Declared 指该文件申报行数。
// 仅凭行数相符不能推定完整，须同时有明确 Complete 证据。
type FileInfo struct {
	Evidence Evidence
	Complete bool
	Declared *int
}

// ListKind 区分基准名单和变更文件。
type ListKind string

const (
	FullList ListKind = "full"
	Changes  ListKind = "changes"
)

// Action 表示一份变更记录的方向。全量名单留空。
type Action string

const (
	Add    Action = "add"
	Remove Action = "remove"
)

// MemberRow 表示一条成分记录。
type MemberRow struct {
	Security SecurityCode
	Action   Action
}

// MemberFile 的 Window 是来源明确覆盖的有效区间。临时调样不会自动推定撤回日期。
type MemberFile struct {
	FileInfo
	Window    Window
	Kind      ListKind
	Temporary bool
	Rows      []MemberRow
}

// WeightRow 是来源披露的单个证券权重。只接受小数比率或百分数。nil 表示未报。
type WeightRow struct {
	Security SecurityCode
	Weight   *model.Value
}

// WeightFile 是 Day 的一次权重快照，公开日期另见 Evidence.Published。
type WeightFile struct {
	FileInfo
	Day  model.Date
	Rows []WeightRow
	// Denominator 记录来源明确列出的权重分母或覆盖口径。空值为未知。
	Denominator string `json:",omitempty"`
}

func (f FileInfo) valid() bool {
	return f.Evidence.valid() && (f.Declared == nil || *f.Declared >= 0)
}

func (f FileInfo) clone() FileInfo {
	f.Evidence = f.Evidence.clone()
	f.Declared = copyOf(f.Declared)
	return f
}

func (s Series) validComposition() bool {
	for _, f := range s.Members {
		w := f.Window
		if !f.FileInfo.valid() || w.Dates.Validate() != nil || !s.Info.Effective.Contains(w.Dates.Start) ||
			!s.Info.Effective.Contains(w.Dates.End) || w.Snapshot && w.Dates.Start != w.Dates.End ||
			f.Kind != FullList && f.Kind != Changes {
			return false
		}
		for _, r := range f.Rows {
			if f.Kind == FullList && r.Action != "" || f.Kind == Changes && r.Action != Add && r.Action != Remove {
				return false
			}
		}
	}
	var zone *time.Location
	if len(s.Weights) > 0 && s.Info.Key.Market == model.MarketCN {
		var err error
		zone, err = time.LoadLocation("Asia/Shanghai")
		if err != nil {
			return false
		}
	}
	for _, f := range s.Weights {
		if !f.FileInfo.valid() || f.Day.Validate() != nil || !s.Info.Effective.Contains(f.Day) || !f.Evidence.onOrAfter(f.Day, zone) {
			return false
		}
	}
	return true
}

// CompositionRequest 查询指定生效日的成员或指定权重日的快照。
// Securities 应覆盖证券原码所在范围及涉及换码的日期。
type CompositionRequest struct {
	Key        Key
	Day        model.Date
	AsOf       time.Time
	Securities *security.Directory
}

func (q CompositionRequest) valid() bool {
	return q.Key.Validate() == nil && q.Day.Validate() == nil && !q.AsOf.IsZero() && q.Securities != nil
}

// Problem 是可由 errors.Is 匹配的问题种类。
type Problem string

const (
	IncompleteFile    Problem = "incomplete_file"
	CountMismatch     Problem = "count_mismatch"
	UnknownSecurity   Problem = "unknown_security"
	DuplicateSecurity Problem = "duplicate_security"
	AbsentRemoval     Problem = "absent_removal"
	MissingWeight     Problem = "missing_weight"
	InvalidWeight     Problem = "invalid_weight"
	MissingMember     Problem = "missing_member"
	UncertainBase     Problem = "uncertain_base"
)

func (p Problem) Error() string { return "index: " + string(p) }

// Issue 定位出现问题的文件、原码和行号。Row 从 1 开始，0 表示文件级或关联缺口。
// 原码可能含用户资料，不复制到公共失败元数据。
type Issue struct {
	Problem  Problem
	Day      model.Date
	Row      int
	Security SecurityCode
}

// Identity 保留文件原码、跨期身份和目标日的证券标识。
type Identity struct {
	Raw        SecurityCode
	ID         security.ID
	Instrument model.InstrumentID
}

// Member 保留最近一次明确纳入本证券的文件日期和原始行号。
type Member struct {
	Identity
	Effective model.Date
	Row       int
}

// AppliedFile 是重建成员时实际使用的一版资料。
type AppliedFile struct {
	FileInfo
	Window    Window
	Kind      ListKind
	Temporary bool
	Rows      int
	Changes   []MemberRow // 仅记录变更文件的公告原行，含调出项。
}

// MemberSet 返回指定日确认的证券、所用文件和已知缺口。
type MemberSet struct {
	Key     Key
	Day     model.Date
	Members []Member
	Applied []AppliedFile
	Issues  []Issue
}

// Weight 同时保留源数值与精确还原的小数比率。
type Weight struct {
	Identity
	Row   int
	Value model.Conversion
}

// WeightSet 只描述一份快照，不做总和归一化。
type WeightSet struct {
	Key Key
	Day model.Date
	FileInfo
	Rows        int
	Weights     []Weight
	Issues      []Issue
	Denominator string `json:",omitempty"`
}
