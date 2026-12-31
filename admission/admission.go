// Package admission 在调用内置数据源之前，按精确的市场、能力和方式检查准入。
// 本包不联网、不验证凭据，也不替代 Provider 的实现和覆盖范围检查。
package admission

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Mode 区分程序化直连、用户自备文件和纯计算。
type Mode string

const (
	Online  Mode = "online"
	File    Mode = "file"
	Compute Mode = "compute"
)

// Path 是一次准入检查的完整键。空场所或空资产仅匹配同样不适用该维度的声明。
type Path struct {
	Source      string
	Market      model.Market
	Venue       model.Venue
	Asset       model.AssetClass
	Capability  string
	Granularity string
	Mode        Mode
}

// Role 标明主用、备用或选型候选。调用者不能据此自动切换来源。
type Role string

const (
	Primary   Role = "primary"
	Backup    Role = "backup"
	Candidate Role = "candidate"
)

// Status 描述维护者对路径的审查结论。Approved 仍需检查使用条件。
type Status string

const (
	Approved  Status = "approved"
	Pending   Status = "pending"
	Suspended Status = "suspended"
	Revoked   Status = "revoked"
)

// Use 表明调用方已核对的输入和用途，无法改变准入状态。
type Use string

const (
	// PersonalCalendar 限本人合法取得、无额外限制的交易所日历、休市通知或准入声明所列的日历核对资料，非商业自用。
	PersonalCalendar Use = "personal-calendar"
	// PersonalResearch 限有权使用的个人非商业学习研究，按对应声明自行直连或解析自备文件。
	PersonalResearch Use = "personal-research"
	// PublishedStatistics 限按栏目规则取得的发布机构自有统计资料，保留来源和指标解释。
	PublishedStatistics Use = "published-statistics"
	// OwnInputs 限用户有权在本地用于计算的输入。
	OwnInputs Use = "own-inputs"
)

// Declaration 是可复制的单条声明，修改返回值不会改写清单。
// Revision 是清单生效版本，ReviewedOn 是审核日期。Reason 记录暂停、待核或撤销的原因。
type Declaration struct {
	Path
	Role        Role
	Status      Status
	RequiredUse Use
	Conditions  string
	Evidence    string
	ReviewedOn  string
	Revision    string
	Reason      string
}

var (
	// ErrUnregistered 表示没有覆盖请求全部维度的声明。
	ErrUnregistered = errors.New("admission: unregistered path")
	// ErrPending 表示证据或授权条件尚待核实。
	ErrPending = errors.New("admission: review pending")
	// ErrSuspended 表示路径已暂停。
	ErrSuspended = errors.New("admission: path suspended")
	// ErrRevoked 表示准入依据已被撤销。
	ErrRevoked = errors.New("admission: approval revoked")
	// ErrConditions 表示调用方未确认该路径要求的使用条件。
	ErrConditions = errors.New("admission: use not covered")
)

// Catalog 是不可变的内置准入快照。零值拒绝所有路径，可供多个调用者并发读取。
type Catalog struct {
	entries map[Path]Declaration
}

// Builtin 返回随 SDK 发布的准入快照。只有代码审查可以扩大内置范围。
func Builtin() Catalog { return builtin }

// Entries 返回全部声明的副本。顺序无关，不能作为选源优先级。
func (c Catalog) Entries() []Declaration {
	entries := make([]Declaration, 0, len(c.entries))
	for _, entry := range c.entries {
		entries = append(entries, entry)
	}
	return entries
}

// Check 精确匹配后检查状态和用途。只有 err 为 nil 才通过本层准入。
// 已登记路径被拒时仍返回原声明，便于定位缺少的证据和条件。
func (c Catalog) Check(path Path, use Use) (Declaration, error) {
	d, ok := c.entries[path]
	if !ok {
		return Declaration{}, ErrUnregistered
	}
	var err error
	switch d.Status {
	case Approved:
		if d.RequiredUse == "" || d.Evidence == "" || d.Revision == "" || d.ReviewedOn == "" || d.Conditions == "" {
			return d, fmt.Errorf("%w: incomplete approval", ErrPending)
		}
		if d.RequiredUse != use {
			return d, fmt.Errorf("%w: %s", ErrConditions, d.Conditions)
		}
		return d, nil
	case Suspended:
		err = ErrSuspended
	case Revoked:
		err = ErrRevoked
	default:
		err = ErrPending
	}
	return d, fmt.Errorf("%w: %s", err, d.Reason)
}

// Disable 在副本上暂停一个已准入的路径，保留原审核依据。原快照和其余路径不变。失败返回原快照。
// 调用方须保存新快照并在后续查询中使用。版本和原因应为可公开的脱敏文字。
func (c Catalog) Disable(path Path, revision, reason string) (Catalog, error) {
	d, ok := c.entries[path]
	if !ok {
		return c, ErrUnregistered
	}
	if d.Status != Approved {
		_, err := c.Check(path, d.RequiredUse)
		return c, err
	}
	if strings.TrimSpace(revision) == "" || revision == d.Revision || strings.TrimSpace(reason) == "" {
		return c, errors.New("admission: suspension requires a new revision and reason")
	}
	d.Status, d.Revision, d.Reason = Suspended, revision, reason
	next := maps.Clone(c.entries)
	next[path] = d
	return Catalog{entries: next}, nil
}
