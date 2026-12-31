package finance

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// DisclosureQuery 选择同一报告。History 为真时按首次披露到更正顺序保留各可见版。
type DisclosureQuery struct {
	Report  ReportKey
	AsOf    time.Time
	History bool
}

func (q DisclosureQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if err := q.Report.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return q.Report.scope(), nil
}

// Disclosures 按目标报告和发布类别分别保存原始披露，不计算预告中点或合成盈利预测。
type Disclosures struct {
	source  string
	notices map[ReportKey]map[Stage][]Notice
}

// NewDisclosures 从有权处理的预告、快报、正式报告字段建立不可变索引。
func NewDisclosures(source string, rows []Notice) (*Disclosures, error) {
	if len(rows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	d := &Disclosures{source: source, notices: make(map[ReportKey]map[Stage][]Notice)}
	for i, n := range rows {
		if err := d.add(n); err != nil {
			return nil, fmt.Errorf("notice %d: %w", i+1, err)
		}
	}
	return d, nil
}

func (d *Disclosures) add(n Notice) error {
	if err := n.Report.Validate(); err != nil {
		return err
	}
	if err := origin(d.source, n.Report).Validate(); err != nil {
		return err
	}
	if n.Stage != Guidance && n.Stage != Flash && n.Stage != Formal ||
		strings.TrimSpace(n.Version) == "" || strings.TrimSpace(n.Reference) == "" || n.Replaces == n.Version {
		return ErrInvalidDisclosure
	}
	if n.Withdrawn {
		if strings.TrimSpace(n.Replaces) == "" || len(n.Figures) != 0 {
			return ErrInvalidDisclosure
		}
	} else if len(n.Figures) == 0 {
		return ErrInvalidDisclosure
	}
	for i, f := range n.Figures {
		if err := f.validate(n.Report, n.Stage); err != nil {
			return fmt.Errorf("figure %d: %w", i+1, err)
		}
	}
	if d.notices[n.Report] == nil {
		d.notices[n.Report] = make(map[Stage][]Notice)
	}
	chain := d.notices[n.Report][n.Stage]
	for _, old := range chain {
		if old.Version == n.Version && reflect.DeepEqual(old, n) {
			return nil
		}
	}
	d.notices[n.Report][n.Stage] = append(chain, n.clone())
	return nil
}

// Lookup 并列返回三个阶段的记录。可显式传入一个或多个阶段缩小范围。
// 截止时没有可见证据的阶段报告未覆盖，不用未来记录证明历史覆盖。
func (d *Disclosures) Lookup(ctx context.Context, q DisclosureQuery, stages ...Stage) (model.Result[Notice], error) {
	var r model.Result[Notice]
	if _, err := q.describe(); err != nil {
		return r, model.NewError(model.ErrInvalidRequest, err)
	}
	if len(stages) == 0 {
		stages = []Stage{Guidance, Flash, Formal}
	}
	r.Meta = origin(d.source, q.Report)
	resolved, missing := 0, 0
	seen := make(map[Stage]bool)
	for _, stage := range stages {
		if err := ctx.Err(); err != nil {
			return model.Result[Notice]{}, err
		}
		if stage != Guidance && stage != Flash && stage != Formal {
			return model.Result[Notice]{}, model.ErrInvalidRequest
		}
		if seen[stage] {
			continue
		}
		seen[stage] = true
		rows := d.notices[q.Report][stage]
		order, err := disclosureOrder(rows, q.AsOf, "", func(n Notice) (string, string, model.Publication) {
			return n.Version, n.Replaces, n.Published
		})
		if err == nil && len(order) == 0 {
			err = model.ErrNotCovered
		}
		if err != nil {
			kind := model.ErrData
			if errors.Is(err, model.ErrNotCovered) {
				missing++
			}
			if errors.Is(err, model.ErrNotCovered) || errors.Is(err, model.ErrTimeUncertain) {
				kind = model.ErrNotCovered
			}
			r.Failures = append(r.Failures, statementFailure(q.Report, string(stage), kind, err))
			continue
		}
		resolved++
		if !q.History {
			order = order[len(order)-1:]
		} else if rows[order[0]].Replaces != "" {
			// 截止时能确认已知版，但不能把部分更正链称为完整历史。
			r.Failures = append(r.Failures, statementFailure(q.Report, string(stage)+".predecessor", model.ErrNotCovered, model.ErrNotCovered))
		}
		for _, i := range order {
			r.Records = append(r.Records, model.Record[Notice]{Value: rows[i].clone()})
		}
	}
	switch {
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case resolved > 0:
		r.Completeness = model.Partial
	case missing == len(seen):
		r.Completeness = model.NotCovered
		r.Failures = nil
	default:
		r.Completeness = model.Failed
	}
	return r, r.Err()
}

var (
	guidanceEndpoint = guanchao.NewEndpoint[DisclosureQuery, Notice]("finance.guidance", DisclosureQuery.describe)
	flashEndpoint    = guanchao.NewEndpoint[DisclosureQuery, Notice]("finance.flash", DisclosureQuery.describe)
)

// GuidanceEndpoint 返回公司业绩预告端点。
func GuidanceEndpoint() *guanchao.Endpoint[DisclosureQuery, Notice] {
	e := *guidanceEndpoint
	return &e
}

// FlashEndpoint 返回业绩快报端点。
func FlashEndpoint() *guanchao.Endpoint[DisclosureQuery, Notice] { e := *flashEndpoint; return &e }

func (d *Disclosures) register(c *guanchao.Client, stage Stage, ep *guanchao.Endpoint[DisclosureQuery, Notice], env guanchao.Environment) error {
	if d == nil {
		return model.ErrInvalidRequest
	}
	var scopes []guanchao.Scope
	seen := make(map[guanchao.Scope]bool)
	for key, byStage := range d.notices {
		scope := key.scope()
		scope.Dates = nil
		if len(byStage[stage]) > 0 && !seen[scope] {
			scopes = append(scopes, scope)
			seen[scope] = true
		}
	}
	if len(scopes) == 0 {
		return model.ErrNotCovered
	}
	p := reportProvider[DisclosureQuery, Notice](func(ctx context.Context, q DisclosureQuery) (model.Result[Notice], error) {
		return d.Lookup(ctx, q, stage)
	})
	return guanchao.RegisterFor(c, ep, d.source, model.MethodCustom, scopes, p, env)
}

// RegisterGuidance 只为已提供业绩预告的报告范围建立查询入口。
func (d *Disclosures) RegisterGuidance(c *guanchao.Client) error {
	return d.RegisterGuidanceFor(c, guanchao.Local)
}

// RegisterGuidanceFor 只为指定环境注册自备业绩预告。
func (d *Disclosures) RegisterGuidanceFor(c *guanchao.Client, env guanchao.Environment) error {
	return d.register(c, Guidance, GuidanceEndpoint(), env)
}

// RegisterFlash 只为已提供快报的报告范围建立查询入口。
func (d *Disclosures) RegisterFlash(c *guanchao.Client) error {
	return d.RegisterFlashFor(c, guanchao.Local)
}

// RegisterFlashFor 只为指定环境注册自备业绩快报。
func (d *Disclosures) RegisterFlashFor(c *guanchao.Client, env guanchao.Environment) error {
	return d.register(c, Flash, FlashEndpoint(), env)
}
