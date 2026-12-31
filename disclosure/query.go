package disclosure

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// ErrUnlinked 表示有后续发布，但缺少被修改版本的可靠标识。
var ErrUnlinked = errors.New("missing reference to prior disclosure")

// Query 在索引日闭区间内检索截至 AsOf 已知的版本。可选条件取交集。
// 不指定 Venue 时核对沪深北三个场所。Source 和 Version 约束渠道与渠道版本。
// Reference 精确匹配跨源身份或来源身份。Parent 查找明确指向该版本的后续动作。
// PageSize 为客户端单页大小，零返回整批。
type Query struct {
	Dates     model.DateRange
	AsOf      time.Time
	Venue     model.Venue
	Security  security.ID
	Category  string
	Event     Event
	Source    string
	Version   string
	Reference content.ID
	Parent    content.ID
	PageSize  int
}

func (q Query) valid() bool {
	return q.Dates.Validate() == nil && !q.AsOf.IsZero() && q.PageSize >= 0 &&
		(q.Venue == "" || slices.Contains(venues, q.Venue)) && (q.Event == "" || q.Event.valid()) &&
		(q.Source == "" || metadata(q.Source, nil).Validate() == nil) && (q.Reference == (content.ID{}) || q.Reference.Validate() == nil) &&
		(q.Parent == (content.ID{}) || q.Parent.Validate() == nil)
}

func (q Query) matches(r Record) bool {
	return q.Dates.Contains(r.Day) && (q.Category == "" || q.Category == r.Category) && (q.Event == "" || q.Event == r.Event) &&
		(q.Version == "" || q.Version == r.Origin.ID.Version) &&
		(q.Parent == (content.ID{}) || q.Parent == r.Parent || r.Event != Original && r.Parent == (content.ID{})) &&
		(q.Reference == (content.ID{}) || q.Reference == r.Origin.ID || q.Reference == r.Canonical)
}

// Item 是一个证券上的一次独立发布。Trusted 表示 ID 来自已核实的 Canonical，
// 否则仅为渠道内编号。Sources 保留各个满足本次筛选的原始版本。
// 公告各渠道引用不同原号且同指可核实的上版时，Parent 为该版的签发身份。
type Item struct {
	Kind     Kind
	Security security.ID
	ID       content.ID
	Trusted  bool
	Event    Event
	Day      model.Date
	Parent   content.ID
	Sources  []Record
}

// Key 是 Stream 和 QueryBatch 可用的业务键，区分证券、索引种类、身份依据及独立动作。
func (i Item) Key() string {
	data, _ := json.Marshal([]any{i.Kind, i.Security, i.Trusted, i.ID, i.Event})
	return string(data)
}

// Notices 返回所有匹配的公告，存在覆盖缺口时同时返回记录和错误。
func (idx *Index) Notices(ctx context.Context, q Query) (model.Result[Item], error) {
	return idx.query(ctx, q, Notice, false)
}

// Hints 按原始渠道和提示类别返回 F10 提示，不从公告生成。
func (idx *Index) Hints(ctx context.Context, q Query) (model.Result[Item], error) {
	return idx.query(ctx, q, Hint, false)
}

type mapping struct {
	instrument model.InstrumentID
	day        model.Date
}

type search struct {
	result       model.Result[Item]
	groups       map[string]int
	ids          map[mapping]security.ID
	mixedParents bool
}

func (idx *Index) query(ctx context.Context, q Query, kind Kind, includeRelated bool) (model.Result[Item], error) {
	if !q.valid() {
		return model.Result[Item]{}, model.ErrInvalidRequest
	}
	s := search{
		result: model.Result[Item]{Meta: metadata(idx.source, &q.Dates), Completeness: model.Complete},
		groups: make(map[string]int), ids: make(map[mapping]security.ID),
	}
	// 关联证券需扫描同窗目录，仍按原请求核验目标证券在每一天的身份。
	scan := q
	if includeRelated {
		scan.Security = ""
	}
	for _, venue := range venues {
		if q.Venue != "" && q.Venue != venue {
			continue
		}
		if err := ctx.Err(); err != nil {
			return model.Result[Item]{}, err
		}
		if err := s.scan(ctx, idx, scan, kind, venue); err != nil {
			return model.Result[Item]{}, err
		}
	}
	if s.mixedParents {
		if err := s.resolveParents(ctx); err != nil {
			return model.Result[Item]{}, err
		}
	}
	if kind == Notice && q.Security != "" {
		if err := s.checkSubject(ctx, idx.directory, q); err != nil {
			return model.Result[Item]{}, err
		}
	}
	if len(s.result.Failures) > 0 {
		s.result.Completeness = model.Partial
	}
	for _, row := range s.result.Records {
		slices.SortFunc(row.Value.Sources, func(a, b Record) int { return strings.Compare(a.Origin.ID.Key(), b.Origin.ID.Key()) })
	}
	slices.SortFunc(s.result.Records, func(a, b model.Record[Item]) int {
		if a.Value.Day != b.Value.Day {
			return strings.Compare(string(b.Value.Day), string(a.Value.Day))
		}
		return strings.Compare(a.Value.Key(), b.Value.Key())
	})
	return s.result, s.result.Err()
}

func (s *search) checkSubject(ctx context.Context, directory *security.Directory, q Query) error {
	// 即使目录没有任何公告，证券名录在该日缺失也不能据此证明该券无公告。
	for day := q.Dates.Start; ; day, _ = day.AddDays(1) {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := directory.Resolve(ctx, security.Query{Market: model.MarketCN, Venue: q.Venue, Asset: model.AssetStock, Day: day, AsOf: q.AsOf, ID: q.Security})
		if err != nil {
			s.result.Failures = append(s.result.Failures, model.Failure{Object: "security", Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}}, Err: model.NewError(model.ErrNotCovered, err)})
		}
		if day == q.Dates.End {
			break
		}
	}
	return nil
}

func (s *search) gap(venue model.Venue, dates model.DateRange, err *model.QueryError) {
	s.result.Failures = append(s.result.Failures, model.Failure{
		Object: string(venue), Coverage: model.Coverage{Market: model.MarketCN, Dates: &dates}, Err: err,
	})
}

// 输入窗口按起日排列。逐段检查并集，不以首尾有记录推断中间日期完整。
func (s *search) scan(ctx context.Context, idx *Index, q Query, kind Kind, venue model.Venue) error {
	next := q.Dates.Start
	for _, a := range idx.archives {
		if a.Kind != kind || a.Venue != venue || q.Source != "" && q.Source != a.Source || a.Dates.Start > q.Dates.End || a.Dates.End < q.Dates.Start {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		dates := model.DateRange{Start: max(a.Dates.Start, q.Dates.Start), End: min(a.Dates.End, q.Dates.End)}
		if next != "" && dates.Start > next {
			end, _ := dates.Start.AddDays(-1)
			s.gap(venue, model.DateRange{Start: next, End: end}, model.NewError(model.ErrNotCovered, nil))
		}
		if dates.End == q.Dates.End {
			next = ""
		} else if next != "" && dates.End >= next {
			next, _ = dates.End.AddDays(1)
		}
		switch {
		case a.Truncated:
			s.gap(venue, dates, model.NewError(model.ErrNotCovered, guanchao.ErrTruncated))
		case !a.Complete || q.AsOf.After(a.Through):
			s.gap(venue, dates, model.NewError(model.ErrNotCovered, nil))
		}
		for _, r := range a.Rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !q.matches(r) {
				continue
			}
			if err := s.include(ctx, idx.directory, q, kind, r); err != nil {
				return err
			}
		}
	}
	if next != "" {
		s.gap(venue, model.DateRange{Start: next, End: q.Dates.End}, model.NewError(model.ErrNotCovered, nil))
	}
	return nil
}

func (s *search) include(ctx context.Context, directory *security.Directory, q Query, kind Kind, r Record) error {
	dates := model.DateRange{Start: r.Day, End: r.Day}
	visible, timing := r.Origin.VisibleAt(q.AsOf)
	if !visible && timing == nil {
		return nil
	}
	key := mapping{r.Instrument, r.Day}
	id, ok := s.ids[key]
	if !ok {
		candidate, err := directory.Resolve(ctx, security.Query{Market: r.Instrument.Market, Venue: r.Instrument.Venue, Asset: r.Instrument.Asset, Code: r.Instrument.Code, Day: r.Day, AsOf: q.AsOf})
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.gap(r.Instrument.Venue, dates, model.NewError(model.ErrNotCovered, err))
			return nil
		}
		id = candidate.ID
		s.ids[key] = id
	}
	if q.Security != "" && id != q.Security {
		return nil
	}
	if timing != nil {
		s.gap(r.Instrument.Venue, dates, model.NewError(model.ErrNotCovered, timing))
		return nil
	}
	if r.Event != Original && r.Parent == (content.ID{}) {
		s.gap(r.Instrument.Venue, dates, model.NewError(model.ErrNotCovered, ErrUnlinked))
		if q.Parent != (content.ID{}) {
			return nil
		}
	}
	identity, trusted := r.identity()
	item := Item{Kind: kind, Security: id, ID: identity, Trusted: trusted, Event: r.Event, Day: r.Day, Parent: r.Parent}
	k := item.Key()
	r.Origin = r.Origin.Clone()
	if i, ok := s.groups[k]; ok {
		existing := &s.result.Records[i].Value
		first := existing.Sources[0]
		if first.Instrument != r.Instrument || first.Issuer != r.Issuer || existing.Day != r.Day {
			return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		if existing.Parent == (content.ID{}) {
			existing.Parent = r.Parent
		} else if r.Parent != (content.ID{}) && existing.Parent != r.Parent {
			if kind != Notice {
				return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			// 同一更正可能分别引用各渠道原号。完整扫描后才能核实这些上版引用。
			s.mixedParents = true
		}
		existing.Sources = append(existing.Sources, r)
		return nil
	}
	item.Sources = []Record{r}
	s.groups[k] = len(s.result.Records)
	s.result.Records = append(s.result.Records, model.Record[Item]{Value: item})
	return nil
}

// 仅使用本次查询实际可见、同一证券的唯一签发版本。各渠道 Parent 留在 Sources，
// 历史时序和增量内容仍以原引用为准，不能用另一渠道的发布时间替代。
func (s *search) resolveParents(ctx context.Context) error {
	rows := s.result.Records
	byStock := make(map[security.ID]versionOwners)
	ambiguous := make([]bool, len(rows))
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := row.Value.Security
		if byStock[key] == nil {
			byStock[key] = versionOwners{}
		}
		byStock[key].add(i, row.Value, ambiguous)
	}
	for i := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := &rows[i].Value
		for _, source := range item.Sources {
			if source.Parent == (content.ID{}) || source.Parent == item.Parent {
				continue
			}
			owners := byStock[item.Security]
			p, ok := owners[item.Parent]
			q, known := owners[source.Parent]
			if !ok || !known || p < 0 || p != q || p == i || ambiguous[p] || !rows[p].Value.Trusted {
				return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			item.Parent = rows[p].Value.ID
		}
	}
	return nil
}
