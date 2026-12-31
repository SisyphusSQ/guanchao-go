package derivative

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// RankingLevel 表明会员统计的正式披露层级。
type RankingLevel string

const (
	ByContract RankingLevel = "contract"
	ByProduct  RankingLevel = "product"
	BySeries   RankingLevel = "series"
)

// RankingScope 指明一份排名的层级与原始分组。合约须给出代码及完整合约月，
// 系列只给 Series，品种只用 FutureDay 的 Product，不拆分或合并汇总项。
type RankingScope struct {
	Level  RankingLevel
	Group  string
	Code   string `json:",omitempty"`
	Month  string `json:",omitempty"`
	Series string `json:",omitempty"`
}

func (s RankingScope) validate() error {
	if strings.TrimSpace(s.Group) == "" {
		return model.ErrInvalidRequest
	}
	switch s.Level {
	case ByContract:
		if strings.TrimSpace(s.Code) != "" && validMonth(s.Month) && s.Series == "" {
			return nil
		}
	case ByProduct:
		if s.Code == "" && s.Month == "" && s.Series == "" {
			return nil
		}
	case BySeries:
		if strings.TrimSpace(s.Series) != "" && s.Code == "" && s.Month == "" {
			return nil
		}
	}
	return model.ErrInvalidRequest
}

// MembersQuery 只查询一份指定分组的披露，成交、持买和持卖分别返回。
type MembersQuery struct {
	FutureDay
	Scope RankingScope
	AsOf  time.Time
}

// Metric 表示一个独立榜单。三个方向同一名次的会员可以不同。
type Metric string

const (
	Traded Metric = "成交"
	Long   Metric = "持买"
	Short  Metric = "持卖"
)

// MemberPosition 保留原表名次、会员标识和两项以手计的数值，Change 允许负数。
type MemberPosition struct {
	Row, Rank        int
	Code, Name       string
	Quantity, Change model.Value
}

// MemberTotal 保存来源合计行。仅“明细合计”与该榜已披露行相加对照。
// “全组合计”可能还包含榜外会员，“合计”表示未说明统计范围。
type MemberTotal struct {
	Row              int
	Scope            string
	Quantity, Change model.Value
}

// MemberRanking 保存实际披露的一组会员明细和可选合计。ReportedCount 是文件声明
// 的披露人数，未知为 nil。实际读到的数量为 len(Members)。仅合约级带 Spec。
type MemberRanking struct {
	FutureReport
	Scope         RankingScope
	Spec          *Specification `json:",omitempty"`
	Metric        Metric
	ReportedCount *int `json:",omitempty"`
	Members       []MemberPosition
	Total         *MemberTotal `json:",omitempty"`
}

var (
	// ErrRankingMissing 表示排名未披露、名次缺口或只有汇总。
	ErrRankingMissing = fmt.Errorf("member disclosure incomplete: %w", model.ErrNotCovered)
	// ErrRankingConflict 表示排名、数量、披露人数或明细合计自相矛盾。
	ErrRankingConflict = errors.New("inconsistent member disclosure")
)

func rankingColumns() []table.Column {
	return []table.Column{{Name: "类别", Kind: table.Text}, {Name: "名次"}, {Name: "会员代码", Kind: table.Text},
		{Name: "会员简称", Kind: table.Text}, {Name: "数量"}, {Name: "增减"}, {Name: "披露数"}}
}

func (m *MemberRanking) add(row table.Row) (int, error) {
	c := row.Cells
	if !c[6].Blank {
		n, err := strconv.Atoi(c[6].Text)
		if err != nil || n < 0 || m.ReportedCount != nil && *m.ReportedCount != n {
			return c[6].Column, ErrRankingConflict
		}
		m.ReportedCount = &n
	}
	q, err := futureNumber(c[4], model.UnitLot, false)
	if err != nil {
		return c[4].Column, err
	}
	delta, err := futureNumber(c[5], model.UnitLot, true)
	if err != nil {
		return c[5].Column, err
	}
	switch mark := c[1].Text; mark {
	case "明细合计", "全组合计", "合计":
		if m.Total != nil || !c[2].Blank || !c[3].Blank {
			return c[1].Column, ErrRankingConflict
		}
		m.Total = &MemberTotal{Row: row.Number, Scope: mark, Quantity: q, Change: delta}
	default:
		n, err := strconv.Atoi(mark)
		if err != nil || n < 1 || strings.TrimSpace(c[2].Text) == "" && strings.TrimSpace(c[3].Text) == "" {
			return c[1].Column, ErrRankingConflict
		}
		m.Members = append(m.Members, MemberPosition{Row: row.Number, Rank: n, Code: c[2].Text, Name: c[3].Text, Quantity: q, Change: delta})
	}
	return 0, nil
}

// 名次来自文件。排序只为对照相邻名次，不能由成交量倒推原名次。
// 明细不全时不拿部分和判断官方合计有误，也不使用合计反推隐去的会员。
func (m *MemberRanking) reconcile(truncated bool) (int, error) {
	slices.SortFunc(m.Members, func(a, b MemberPosition) int { return cmp.Compare(a.Rank, b.Rank) })
	missing := len(m.Members) == 0 || m.ReportedCount != nil && *m.ReportedCount != len(m.Members)
	type memberID struct{ code, name string }
	seen := make(map[memberID]bool)
	var previous *model.Decimal
	var total, change big.Rat
	haveChanges := true
	for i, row := range m.Members {
		key := memberID{code: row.Code}
		if key.code == "" {
			key.name = row.Name
		}
		if seen[key] || i > 0 && m.Members[i-1].Rank == row.Rank ||
			m.ReportedCount != nil && row.Rank > *m.ReportedCount {
			return row.Row, ErrRankingConflict
		}
		seen[key] = true
		if row.Rank != i+1 {
			missing = true
		}
		if q := row.Quantity.Number; q == nil {
			missing = true
		} else {
			if previous != nil && q.Cmp(*previous) > 0 {
				return row.Row, ErrRankingConflict
			}
			previous = q
			total.Add(&total, q.Rat())
		}
		if d := row.Change.Number; d == nil {
			haveChanges = false
		} else {
			change.Add(&change, d.Rat())
		}
	}
	if missing {
		return 0, ErrRankingMissing
	}
	// 摘录或截断后的前几名可能连续，但缺少榜尾。未声明披露数就不能核全榜合计。
	if (m.Excerpt || truncated) && m.ReportedCount == nil {
		return 0, nil
	}
	if sum := m.Total; sum != nil && sum.Scope == "明细合计" {
		if n := sum.Quantity.Number; n != nil && total.Cmp(n.Rat()) != 0 {
			return sum.Row, ErrRankingConflict
		}
		if n := sum.Change.Number; haveChanges && n != nil && change.Cmp(n.Rat()) != 0 {
			return sum.Row, ErrRankingConflict
		}
	}
	return 0, nil
}

// Members 按真实披露层次读取三个榜单。某一榜缺项或冲突时其他榜仍可使用。
func (b *Futures) Members(ctx context.Context, q MembersQuery) (model.Result[MemberRanking], error) {
	var out model.Result[MemberRanking]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = q.meta(b.source)
	key := reportKey{FutureDay: q.FutureDay, ranking: q.Scope}
	s, err := b.selectSheet(key, q.AsOf)
	problem := func(object string, row, col int, err error) {
		reportFailure(&out, key, s.Version, object, row, col, err)
	}
	if err != nil {
		if err == model.ErrNotCovered {
			err = ErrRankingMissing
		}
		problem("future.members", 0, 0, err)
		return finish(out)
	}
	if s.Excerpt {
		problem("future.members.excerpt", 0, 0, ErrReportExcerpt)
	}
	if s.err != nil {
		problem("future.members.file", 0, 0, s.err)
		if len(s.rows) == 0 {
			return finish(out)
		}
	}
	var spec Specification
	if q.Scope.Level == ByContract {
		spec, err = q.resolve(ctx, b.catalog, q.Scope.Code, q.Scope.Month, q.AsOf)
		if err != nil {
			problem("future.contract", 0, 0, err)
			return finish(out)
		}
	}
	rows := make(map[Metric][]table.Row)
	for _, row := range s.rows {
		if err := ctx.Err(); err != nil {
			return model.Result[MemberRanking]{}, err
		}
		kind := Metric(row.Cells[0].Text)
		switch kind {
		case Traded, Long, Short:
			rows[kind] = append(rows[kind], row)
		default:
			problem("future.members", row.Number, row.Cells[0].Column, model.ErrParse)
		}
	}
lists:
	for _, side := range []struct {
		metric Metric
		object string
	}{
		{Traded, "future.members.traded"}, {Long, "future.members.long"}, {Short, "future.members.short"},
	} {
		m := MemberRanking{FutureReport: s.FutureReport.clone(), Scope: q.Scope, Metric: side.metric}
		if spec.Rule != nil {
			r := spec.Rule.clone()
			m.Spec = &Specification{Contract: spec.Contract.clone(), Rule: &r}
		}
		for _, row := range rows[side.metric] {
			if err := ctx.Err(); err != nil {
				return model.Result[MemberRanking]{}, err
			}
			if col, err := m.add(row); err != nil {
				problem(side.object, row.Number, col, err)
				continue lists
			}
		}
		if row, err := m.reconcile(s.err != nil); err != nil {
			problem(side.object, row, 0, err)
			if !errors.Is(err, ErrRankingMissing) || len(m.Members) == 0 && m.Total == nil {
				continue
			}
		}
		if m.Metric == Traded && m.VolumeBasis == "" || m.Metric != Traded && m.PositionBasis == "" {
			problem(side.object, 0, 0, ErrCountingMissing)
		}
		out.Records = append(out.Records, model.Record[MemberRanking]{Value: m})
	}
	return finish(out)
}
