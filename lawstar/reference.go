package lawstar

import (
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/news"
)

// Reference 由持有人依据正式原件核对。本轮订阅的 LawID 对应特定渠道的
// Official 编号与版本，不得把上一轮的相同编号或同题文件直接当成本轮依据。
type Reference struct {
	Batch, LawID string
	Official     content.ID
}

// CheckReference 对照持有人已确认的映射与可见的政策目录版本。
// 只核实标识、标题、机关、文号、发布日及施行日是否一致，不推导法律效力、
// 修订、废止或数据使用权。入口真实性、对应文件和正文版本需另核。
func (v Change) CheckReference(link Reference, e news.Entry, asOf time.Time) error {
	if asOf.IsZero() || link.Official.Validate() != nil || e.Origin.Validate() != nil ||
		(content.ID{Namespace: "lawstar", Value: link.LawID, Version: link.Batch}).Validate() != nil {
		return model.ErrInvalidRequest
	}
	if v.Batch != link.Batch || v.LawID != link.LawID || link.Official != e.Origin.ID {
		return guanchao.ErrKeyConflict
	}
	p := e.Regulation
	if p == nil || e.Origin.URL == "" || strings.TrimSpace(p.Authority) == "" || strings.TrimSpace(p.Category) == "" ||
		strings.TrimSpace(p.Number) == "" || strings.TrimSpace(e.Title) == "" || p.Effective == "" ||
		v.Published == "" || v.Effective == "" || strings.TrimSpace(v.Number) == "" ||
		strings.TrimSpace(v.Title) == "" || strings.TrimSpace(v.Department) == "" {
		return model.ErrNotCovered
	}
	if v.Collected.Time().IsZero() || p.FirstCollected.Time().IsZero() {
		return model.ErrTimeUncertain
	}
	if v.Collected.Time().After(asOf) || p.FirstCollected.Time().After(asOf) ||
		e.BackfilledAt != nil && e.BackfilledAt.Time().After(asOf) {
		return model.ErrNotCovered
	}
	visible, err := e.Origin.VisibleAt(asOf)
	if err != nil {
		return err
	}
	if !visible {
		return model.ErrNotCovered
	}
	days, err := e.Origin.Published.DatesIn("Asia/Shanghai")
	if err != nil {
		return err
	}
	if days.Start != days.End {
		return model.ErrTimeUncertain
	}
	if v.Effective.Validate() != nil || p.Effective.Validate() != nil || v.Published.Validate() != nil {
		return model.ErrInvalidTime
	}
	if e.Title != v.Title || p.Authority != v.Department || p.Number != v.Number ||
		v.Published != days.Start || p.Effective != v.Effective {
		return guanchao.ErrKeyConflict
	}
	return nil
}
