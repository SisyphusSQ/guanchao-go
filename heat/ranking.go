package heat

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Definition 是同一渠道内的榜单口径。Method 应含算法版本、榜深与并列规则。
// 只有名次、没有热度值时 Unit 可空。
type Definition struct {
	Name      string
	Frequency string
	Method    string
	Unit      string
}

// Edition 标明一版榜。Observed 留空表示只有 Day 的日期粒度。
type Edition struct {
	Header
	Definition Definition
	Observed   *model.Instant
}

// Entry 是来源原报的股票名次与可选热度，不按分数重新排名。
type Entry struct {
	ID    security.ID
	Rank  int
	Score *model.Decimal
}

// Snapshot 是同一来源、范围、口径与观察时点的一版榜单。
type Snapshot struct {
	Edition
	Rows []Entry
}

func (e Edition) observation() model.Publication {
	if e.Observed != nil {
		return model.Publication{At: e.Observed}
	}
	return model.Publication{Day: e.Day, Zone: "Asia/Shanghai"}
}

func (s *Snapshot) prepare() error {
	if err := s.Header.prepare(len(s.Rows), s.Rows != nil); err != nil || s.Status == Denied {
		return err
	}
	d := s.Definition
	if strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Frequency) == "" || strings.TrimSpace(d.Method) == "" {
		return model.ErrData
	}
	if s.Observed != nil {
		day, err := model.DateAt(s.Observed.Time(), "Asia/Shanghai")
		if err != nil || day != s.Day {
			return model.ErrData
		}
	}
	if earlier(s.Origin.Published, s.observation()) {
		return model.ErrData
	}
	seen := make(map[security.ID]bool)
	slices.SortStableFunc(s.Rows, func(a, b Entry) int { return cmp.Compare(a.Rank, b.Rank) })
	for i, r := range s.Rows {
		if strings.TrimSpace(string(r.ID)) == "" || seen[r.ID] || r.Rank < 1 ||
			r.Score != nil && strings.TrimSpace(d.Unit) == "" {
			return model.ErrData
		}
		seen[r.ID] = true
		// 从 1 起的顺序、竞争与稠密排名都不应超过当前位置。能证实缺行时不采信完整声明。
		if r.Rank > i+1 {
			s.Status = Truncated
		}
	}
	return nil
}

// Position 关联当日股票身份。Tied 为 nil 表示资料不全，无法排除另有同名次者。
// Instrument 为 nil 时保留来源行，但不据此判断该证券的变动。
type Position struct {
	Entry
	Instrument *model.InstrumentID
	Tied       *bool
}

// Ranking 是按名次升序的来源榜，同名次保留原序。Source 是本地文件标识。
type Ranking struct {
	Source string
	Edition
	Rows []Position
}

// Ranking 查询明确指定的一版。截断、覆盖不足或身份缺口同时返回已知行和 model.ErrPartial。
func (idx *Index) Ranking(ctx context.Context, id content.ID, asOf time.Time) (Ranking, error) {
	if id.Validate() != nil || asOf.IsZero() {
		return Ranking{}, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return Ranking{}, err
	}
	s, ok := idx.rankings[id]
	if !ok {
		return Ranking{}, model.ErrNotCovered
	}
	if err := s.available(asOf); err != nil {
		return Ranking{}, err
	}
	out := Ranking{Source: idx.source, Edition: s.Edition, Rows: make([]Position, len(s.Rows))}
	out.Header = s.Header.clone()
	out.Observed = copyOf(s.Observed)
	causes := []error{s.Status.gap()}
	for i, r := range s.Rows {
		inst, err := idx.resolve(ctx, r.ID, s.Day, asOf)
		if ctx.Err() != nil {
			return Ranking{}, ctx.Err()
		}
		if err != nil {
			causes = append(causes, err)
		}
		r.Score = copyOf(r.Score)
		p := Position{Entry: r, Instrument: inst}
		tied := i > 0 && s.Rows[i-1].Rank == r.Rank || i+1 < len(s.Rows) && s.Rows[i+1].Rank == r.Rank
		if tied || s.Status == Complete {
			p.Tied = &tied
		}
		out.Rows[i] = p
	}
	return out, partial(causes)
}

// ErrIncomparable 表示榜单来源、口径、范围不一致或无法确认先后。
var ErrIncomparable = errors.New("heat: incomparable rankings")

func compareEditions(prev, curr Edition) error {
	if prev.Origin.Publisher != curr.Origin.Publisher ||
		prev.Scope != curr.Scope || prev.Definition != curr.Definition {
		return ErrIncomparable
	}
	// 同一观察时点的修订不构成两次排名。两版实际公开时间也须可排序。
	for _, pair := range [][2]model.Publication{{prev.observation(), curr.observation()}, {prev.Origin.Published, curr.Origin.Published}} {
		i, err := model.LatestPublished([]model.VersionTimes{{Published: pair[0]}, {Published: pair[1]}})
		if err != nil || i != 1 {
			return errors.Join(ErrIncomparable, err)
		}
	}
	return nil
}

// State 描述两版之间可以确认的变化。新入与退出均仅针对所选的榜。
type State string

const (
	Ranked          State = "ranked" // 两边均有原报排名。
	Entered         State = "entered"
	Exited          State = "exited"
	UnknownPrevious State = "unknown_previous"
	UnknownCurrent  State = "unknown_current"
	UnknownIdentity State = "unknown_identity"
)

// Change 仅在两边都可确认时计算 Delta = 旧名次 − 新名次。正数为提升。
type Change struct {
	ID       security.ID
	Previous *Position
	Current  *Position
	State    State
	Delta    *int
}

// Comparison 保留来源版本与逐股推导值。先按本榜顺序，再附只在前榜出现的行。
type Comparison struct {
	Source   string
	Previous *Edition
	Current  Edition
	Changes  []Change
}

// Compare 对比显式指定的两版。前榜 ID 为零或前榜不可用时，保留当前榜及未知前值。
// 无法确认两版可比时返回 ErrIncomparable，不跨来源或口径推导。
func (idx *Index) Compare(ctx context.Context, previous, current content.ID, asOf time.Time) (Comparison, error) {
	curr, currErr := idx.Ranking(ctx, current, asOf)
	if currErr != nil && !errors.Is(currErr, model.ErrPartial) {
		return Comparison{}, currErr
	}
	out := Comparison{Source: idx.source, Current: curr.Edition}
	var prev Ranking
	var prevErr error = model.ErrNotCovered
	if previous != (content.ID{}) {
		if previous.Namespace != "" && previous.Namespace != current.Namespace {
			return Comparison{}, ErrIncomparable
		}
		prev, prevErr = idx.Ranking(ctx, previous, asOf)
	}
	if prevErr == nil || errors.Is(prevErr, model.ErrPartial) {
		if err := compareEditions(prev.Edition, curr.Edition); err != nil {
			return Comparison{}, err
		}
		out.Previous = &prev.Edition
	} else if !errors.Is(prevErr, model.ErrNotCovered) && !errors.Is(prevErr, model.ErrUnauthorized) {
		return Comparison{}, prevErr
	}

	byID := make(map[security.ID]*Position, len(prev.Rows))
	for i := range prev.Rows {
		byID[prev.Rows[i].ID] = &prev.Rows[i]
	}
	for i := range curr.Rows {
		p := &curr.Rows[i]
		old := byID[p.ID]
		delete(byID, p.ID)
		c := Change{ID: p.ID, Previous: old, Current: p}
		switch {
		case p.Instrument == nil || old != nil && old.Instrument == nil:
			c.State = UnknownIdentity
		case old != nil:
			delta := old.Rank - p.Rank
			c.State, c.Delta = Ranked, &delta
		case prev.Status == Complete:
			c.State = Entered
		default:
			c.State = UnknownPrevious
		}
		out.Changes = append(out.Changes, c)
	}
	for i := range prev.Rows {
		p := &prev.Rows[i]
		if byID[p.ID] == nil {
			continue
		}
		c := Change{ID: p.ID, Previous: p, State: UnknownCurrent}
		if p.Instrument == nil {
			c.State = UnknownIdentity
		} else if curr.Status == Complete {
			c.State = Exited
		}
		out.Changes = append(out.Changes, c)
	}
	if err := ctx.Err(); err != nil {
		return Comparison{}, err
	}
	return out, partial([]error{prevErr, currErr})
}
