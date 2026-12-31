package finance

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/revision"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ErrFilingConflict 表示同版不同依据、分支更正或版本关系与实际披露次序矛盾。
var ErrFilingConflict = errors.New("conflicting financial disclosures")

func disclosureOrder[T any](rows []T, asOf time.Time, only string, info func(T) (string, string, model.Publication)) ([]int, error) {
	return revision.Order(rows, asOf, only, ErrFilingConflict, info)
}

func selectEdition(q FilingQuery, rows []Filing) (*Filing, error) {
	order, err := disclosureOrder(rows, q.AsOf, q.Version, func(f Filing) (string, string, model.Publication) {
		return f.Version, f.Replaces, f.Published
	})
	if err != nil || len(order) == 0 {
		return nil, err
	}
	selected := rows[order[len(order)-1]].clone()
	if !q.Latest {
		// 采集时间不限制已披露事实的可见性，但也不暴露截止点之后的采集活动。
		selected.Collected = slices.DeleteFunc(selected.Collected, func(t model.Instant) bool { return t.Time().After(q.AsOf) })
		if len(selected.Collected) == 0 {
			selected.Collected = nil
		}
	}
	return &selected, nil
}

var versions = guanchao.NewEndpoint[FilingQuery, Filing]("finance.versions", FilingQuery.describe)

// FilingEndpoint 返回财报版本端点，注册与查询共用此定义。
func FilingEndpoint() *guanchao.Endpoint[FilingQuery, Filing] {
	ep := *versions
	return &ep
}

// Register 把索引中实际存在的市场、场所及资产组合注册为本地自有来源。
// 某期某表是否有记录，仍由查询结果说明。
func (idx *Index) Register(client *guanchao.Client) error {
	return idx.RegisterFor(client, guanchao.Local)
}

// RegisterFor 为已获准的环境注册披露索引。不开放报表科目或计算端点。
func (idx *Index) RegisterFor(client *guanchao.Client, env guanchao.Environment) error {
	if idx == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(client, FilingEndpoint(), idx.source, model.MethodCustom, idx.scopes(), idx, env)
}

func (idx *Index) scopes() []guanchao.Scope {
	seen := make(map[guanchao.Scope]bool)
	var scopes []guanchao.Scope
	for key := range idx.rows {
		scope := key.report.scope()
		scope.Dates = nil
		if !seen[scope] {
			scopes = append(scopes, scope)
			seen[scope] = true
		}
	}
	return scopes
}

// FetchPage 按显式报告条件查询一页。没有下一页。
func (idx *Index) FetchPage(ctx context.Context, q FilingQuery, cursor string) (guanchao.Page[Filing], error) {
	if cursor != "" {
		return guanchao.Page[Filing]{}, model.ErrInvalidRequest
	}
	r, err := idx.Lookup(ctx, q)
	if r.Completeness != "" {
		err = nil
	} // 客户端从结果中汇总失败原因。
	return guanchao.Page[Filing]{Result: r}, err
}
