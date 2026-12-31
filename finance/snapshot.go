package finance

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// SnapshotQuery 汇总同一报告范围、同一版号的三表本期项目。
// 与 FilingQuery 相同，Latest 与 AsOf 二选一，可以指定 Version。
type SnapshotQuery struct {
	Report  ReportKey
	AsOf    time.Time
	Latest  bool
	Version string
}

func (q SnapshotQuery) filing(k Kind) FilingQuery {
	return FilingQuery{Report: q.Report, Kind: k, Version: q.Version, Latest: q.Latest, AsOf: q.AsOf}
}

func (q SnapshotQuery) describe() (guanchao.Scope, error) { return q.filing(BalanceSheet).describe() }

// Snapshot 保留已取得报表的版本依据和本期摘要。某项没有键表示未取得该字段。
// 有键却没有金额时读取 Item.Source.Absence，不能把空项当成零。
type Snapshot struct {
	Report     ReportKey
	Version    string
	Filings    map[Kind]Filing
	Highlights map[Account]Item
}

var highlights = []Account{Assets, Liabilities, Equity, ParentEquity, Revenue, Cost, OperatingProfit, NetProfit, ParentProfit, OperatingCash, InvestingCash, FinancingCash, ClosingCash}

// Snapshot 逐表核对已披露版本。任意两张可见报表版本不一致就拒绝拼接。
// 缺失一张表时仍可按返回的失败范围使用同版其他表中的项目。
func (b *Book) Snapshot(ctx context.Context, q SnapshotQuery) (model.Result[Snapshot], error) {
	var r model.Result[Snapshot]
	if _, err := q.describe(); err != nil {
		return r, model.NewError(model.ErrInvalidRequest, err)
	}
	r.Meta = origin(b.index.source, q.Report)
	r.Meta.Origin = model.OriginDerived
	out := Snapshot{Report: q.Report, Filings: make(map[Kind]Filing), Highlights: make(map[Account]Item)}
	var missing []Kind
	uncovered := 0
	for _, kind := range []Kind{BalanceSheet, IncomeStatement, CashFlowStatement} {
		table, err := b.Statement(ctx, q.filing(kind))
		if table.Completeness == "" {
			return model.Result[Snapshot]{}, err
		}
		r.Failures = append(r.Failures, table.Failures...)
		if len(table.Records) == 0 {
			if len(table.Failures) == 0 {
				if table.Completeness == model.NotCovered {
					uncovered++
				}
				missing = append(missing, kind)
			}
			continue
		}
		s := table.Records[0].Value
		if out.Version != "" && s.Filing.Version != out.Version {
			r.Completeness = model.Failed
			r.Failures = append(r.Failures, statementFailure(q.Report, "version", model.ErrData, ErrFilingConflict))
			return r, r.Err()
		}
		out.Version = s.Filing.Version
		out.Filings[kind] = s.Filing
		for _, account := range highlights {
			if account.Kind() != kind {
				continue
			}
			if item, err := s.Find(account, Current); err == nil {
				out.Highlights[account] = item
			}
		}
	}
	if len(missing) == 3 && uncovered == 0 {
		r.Completeness = model.Complete
		return r, nil
	}
	if uncovered == 3 {
		r.Completeness = model.NotCovered
		return r, r.Err()
	}
	for _, k := range missing {
		r.Failures = append(r.Failures, statementFailure(q.Report, string(k), model.ErrNotCovered, ErrMissingStatement))
	}
	if len(out.Filings) == 0 {
		r.Completeness = model.Failed
		return r, r.Err()
	}
	r.Completeness = model.Complete
	if len(r.Failures) > 0 {
		r.Completeness = model.Partial
	}
	r.Records = []model.Record[Snapshot]{{Value: out}}
	return r, r.Err()
}

// ErrMissingStatement 表示对照三张报表时有一张未能取得。
var ErrMissingStatement = errors.New("financial statement not available")

var (
	statements = guanchao.NewEndpoint[FilingQuery, Statement]("finance.statements", FilingQuery.describe)
	snapshots  = guanchao.NewEndpoint[SnapshotQuery, Snapshot]("finance.snapshot", SnapshotQuery.describe)
)

// StatementEndpoint 返回三表查询端点。Kind 选择一张报表。
func StatementEndpoint() *guanchao.Endpoint[FilingQuery, Statement] { e := *statements; return &e }

// SnapshotEndpoint 返回本期摘要端点。
func SnapshotEndpoint() *guanchao.Endpoint[SnapshotQuery, Snapshot] { e := *snapshots; return &e }

type reportProvider[Q, T any] func(context.Context, Q) (model.Result[T], error)

func (p reportProvider[Q, T]) FetchPage(ctx context.Context, q Q, cursor string) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, model.ErrInvalidRequest
	}
	r, err := p(ctx, q)
	if r.Completeness != "" {
		err = nil
	}
	return guanchao.Page[T]{Result: r}, err
}

// 同一账簿各端点单独注册，不能依据计算授权同时开放底层报表。
func registerBook[Q, T any](c *guanchao.Client, b *Book, ep *guanchao.Endpoint[Q, T], method model.Method, provider reportProvider[Q, T], env guanchao.Environment) error {
	if b == nil || b.index == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, ep, b.index.source, method, b.index.scopes(), provider, env)
}

// RegisterStatements 注册单表查询。与摘要入口独立，不自动注册其他能力。
func (b *Book) RegisterStatements(c *guanchao.Client) error {
	return b.RegisterStatementsFor(c, guanchao.Local)
}

// RegisterStatementsFor 为指定环境注册单表查询，不同时开放摘要。
func (b *Book) RegisterStatementsFor(c *guanchao.Client, env guanchao.Environment) error {
	return registerBook(c, b, StatementEndpoint(), model.MethodCustom, b.Statement, env)
}

// RegisterSnapshots 注册三表同版摘要查询。
func (b *Book) RegisterSnapshots(c *guanchao.Client) error {
	return b.RegisterSnapshotsFor(c, guanchao.Local)
}

// RegisterSnapshotsFor 为指定环境注册三表摘要查询，仍按截止时刻选择同一报告版本。
func (b *Book) RegisterSnapshotsFor(c *guanchao.Client, env guanchao.Environment) error {
	return registerBook(c, b, SnapshotEndpoint(), model.MethodCustom, b.Snapshot, env)
}
