package news

import (
	"errors"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Policy 是境内政策及监管文件目录，按整份文件的公开证据检索。
const Policy Kind = "policy"

// Regulation 记录本次公开的正式文件属性。Authority 是发文机关，
// 可与发布此版本的 Origin.Publisher 不同。日期按上海自然日。
// RepealsPrevious 仅表示本文件明确废止 Previous 的日期，不回写旧版。
// 未知日期留空，单项条款或过渡期不推算整份文件的时效。
type Regulation struct {
	Authority, Number, Category string
	Issued                      model.Date    `json:",omitempty"`
	Revised                     model.Date    `json:",omitempty"`
	Effective                   model.Date    `json:",omitempty"`
	RepealsPrevious             model.Date    `json:",omitempty"`
	FirstCollected              model.Instant `json:",omitzero"`
}

func (r Regulation) valid(previous content.ID) bool {
	return strings.TrimSpace(r.Authority) != "" && strings.TrimSpace(r.Category) != "" &&
		(r.RepealsPrevious == "" || previous != (content.ID{}))
}

// PolicyFilter 按发文机关、文号、类别原文精确匹配，空值表示不限。
// 具体文号查询在遇到同范围内的缺号文件时报未覆盖。
type PolicyFilter struct {
	Authority, Number, Category string
}

// ErrPolicyNumber 表示文号缺失，无法判断是否满足给定文号。
var ErrPolicyNumber = errors.New("news: unknown document number")

func (f PolicyFilter) includes(r Regulation) (bool, error) {
	if f.Authority != "" && f.Authority != r.Authority || f.Category != "" && f.Category != r.Category {
		return false, nil
	}
	if f.Number != "" && strings.TrimSpace(r.Number) == "" {
		return false, ErrPolicyNumber
	}
	return f.Number == "" || f.Number == r.Number, nil
}

// DatePosition 比较业务日和文件中已列的日期，不据此判定法律效力。
type DatePosition string

const (
	Unspecified DatePosition = "unspecified" // 未提供日期。
	Upcoming    DatePosition = "upcoming"    // 尚未到达。
	Reached     DatePosition = "reached"     // 当日或已过。
)

// Milestones 保留施行与废止前版两个独立日期的比较结果。
type Milestones struct {
	Effective, RepealsPrevious DatePosition
}

// On 对已从 Lookup 或 Changes 取得的版本，比较业务日和明示日期。
// 调用者另用 AsOf 约束当时已经公开的版本。
func (r Regulation) On(day model.Date) (Milestones, error) {
	if day.Validate() != nil || r.Effective != "" && r.Effective.Validate() != nil || r.RepealsPrevious != "" && r.RepealsPrevious.Validate() != nil {
		return Milestones{}, model.ErrInvalidRequest
	}
	compare := func(d model.Date) DatePosition {
		if d == "" {
			return Unspecified
		}
		if d > day {
			return Upcoming
		}
		return Reached
	}
	return Milestones{Effective: compare(r.Effective), RepealsPrevious: compare(r.RepealsPrevious)}, nil
}

var policyEndpoint = endpoint(Policy)

// PolicyEndpoint 查询持有人提供的政策及监管文件索引。
func PolicyEndpoint() *guanchao.Endpoint[Query, Item] { ep := *policyEndpoint; return &ep }

// RegisterPolicy 注册对应文件中的政策及监管目录。
func (idx *Index) RegisterPolicy(c *guanchao.Client) error {
	return idx.RegisterPolicyFor(c, guanchao.Local)
}

// RegisterPolicyFor 仅登记自备政策及监管资料获准的使用环境。
func (idx *Index) RegisterPolicyFor(c *guanchao.Client, env guanchao.Environment) error {
	return idx.register(c, Policy, policyEndpoint, env)
}
