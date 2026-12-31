// Package sector 按生效日和信息截止时刻回放用户获权的行业、概念及地域归属。
package sector

import (
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Kind 是一套分类的归属规则。行业为一条层级路径，概念和地域允许多条路径。
type Kind string

const (
	Industry Kind = "industry"
	Concept  Kind = "concept"
	Region   Kind = "region"
)

// Key 标识一套分类。相同代码或名称在不同体系、版本和类型之间彼此独立。
type Key struct {
	Market  model.Market
	System  string
	Version string
	Kind    Kind
}

func (k Key) valid() bool {
	return (model.Coverage{Market: k.Market}).Validate() == nil && strings.TrimSpace(k.System) != "" &&
		(k.Version == "" || strings.TrimSpace(k.Version) != "") &&
		(k.Kind == Industry || k.Kind == Concept || k.Kind == Region)
}

// Node 是版本内代码唯一的分类。根节点 Level 为 1。只有代码时 Name 留空。
type Node struct {
	Code   string
	Name   string
	Level  int
	Parent string
}

// Header 描述同一版分类在一段闭区间的档案。Edition 是档案批次，区别于分类版本。
// Snapshot 只适用于单日。Complete 只能在已确认档案覆盖所声明的证券和时间范围时设置。
type Header struct {
	Key       Key
	Dates     model.DateRange
	Published model.Publication
	Edition   string
	Scope     string // 资料实际覆盖的证券范围。
	Snapshot  bool
	Complete  bool
	Collected *model.Instant `json:",omitempty"` // 取得这批资料的时刻，不决定历史可见性。
}

// Change 表示一个生效边界及对应公告。二者独立。
type Change struct {
	Day       model.Date
	Published model.Publication
}

// Assignment 是一段归属，Enter 为首次确认在列日，Leave 为首个不在列日。
// 快照的 Enter 只表示当天在列。无 Leave 不能将归属延续到档案以外。
type Assignment struct {
	ID    security.ID
	Code  string
	Enter Change
	Leave *Change
}

// Archive 是一个分类版本的一段档案。每条归属填写最具体的代码，由父级链还原上层。
type Archive struct {
	Header
	Nodes []Node
	Rows  []Assignment
}

// Query 只在指定体系、类型和市场下查询。Version 为空时须恰有一个适用版本。
// ID 查证券归属，Code 查板块成员。两者同时指定取交集，均空查整个截面。
type Query struct {
	Key  Key
	Day  model.Date
	AsOf time.Time
	ID   security.ID
	Code string
}

func (q Query) valid() bool {
	return q.Key.valid() && q.Day.Validate() == nil && !q.AsOf.IsZero() &&
		(q.ID == "" || strings.TrimSpace(string(q.ID)) != "") && (q.Code == "" || strings.TrimSpace(q.Code) != "")
}

// HistoryRequest 按指定日期序列追溯一只证券。Days 必须严格递增，缺少的日子不插值。
type HistoryRequest struct {
	Key  Key
	ID   security.ID
	Days []model.Date
	AsOf time.Time
}

func (q HistoryRequest) valid() bool {
	if len(q.Days) == 0 || !q.Key.valid() || q.AsOf.IsZero() || strings.TrimSpace(string(q.ID)) == "" {
		return false
	}
	for i, day := range q.Days {
		if day.Validate() != nil || i > 0 && day <= q.Days[i-1] {
			return false
		}
	}
	return true
}

// Path 从根到直接归属的分类。仅返回截至查询时刻可知的边界。
type Path struct {
	Nodes []Node
	Enter Change
	Leave *Change
}

// Member 是一个证券在业务日适用的身份和匹配路径。多标签不重复成员。
type Member struct {
	ID         security.ID
	Instrument model.InstrumentID
	Paths      []Path
}

// View 是一个确定版本的单日结果，Nodes 提供该版字典，包括没有成员的分类。
type View struct {
	Header
	Day     model.Date
	Nodes   []Node
	Members []Member
	// Withdrawals 只列查询当天已生效且已公开的概念调出，保留直接分类原码。
	// 未列出不表示已确认无变更，不能从缺席推导调出。
	Withdrawals []Assignment `json:",omitempty"`
	Issues      []Issue
}

// Issue 定位当前档案中的缺口，Row 为原始归属行号，从 1 开始，0 为非行级问题。
type Issue struct {
	Problem Problem
	ID      security.ID
	Code    string
	Row     int
}

// Problem 可用 errors.Is 区分部分结果的原因。
type Problem string

const (
	Incomplete      Problem = "incomplete"
	UnknownClass    Problem = "unknown_class"
	UnknownSecurity Problem = "unknown_security"
	Conflict        Problem = "conflicting_membership"
	Uncertain       Problem = "uncertain_publication"
)

func (p Problem) Error() string { return "sector: " + string(p) }

var (
	// ErrSnapshotOnly 表示来源仅有其他日期的快照。
	ErrSnapshotOnly = errors.New("sector: snapshot only")
	// ErrNotPublished 表示目标日的档案在截止时刻尚未公开。
	ErrNotPublished = errors.New("sector: archive not published")
	// ErrInvalidArchive 表示档案时间、分类树或适用范围不合法。
	ErrInvalidArchive = errors.New("sector: invalid archive")
)
