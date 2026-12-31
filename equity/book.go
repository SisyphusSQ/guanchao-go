package equity

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Disclosure 以完整证券身份、方案号和版本标识一次披露。
// Published 填本版实际公开时间，Reference 填可公开的公告编号或出处标识。
// Replaces 指向同一方案在资料集内的前一版。首版可留空。
type Disclosure struct {
	ID        model.InstrumentID
	PlanID    string
	Version   string
	Replaces  string `json:",omitempty"`
	Published model.Publication
	Reference string
}

// Plan 是一个版本的完整方案，修订时给出本版全部项目。不同批次使用不同 PlanID。
type Plan struct {
	Disclosure
	Stage   Stage
	Actions []Action
	// Collected 是本版的实际取得时刻，不能用于推断发布时间。
	Collected *model.Instant `json:",omitempty"`
}

// PlanQuery 查询截止时点已公开的方案。PlanID 留空表示全部方案。
// 默认每个方案只返回当时的有效版本。History 为真时返回已知版本链。
type PlanQuery struct {
	ID      model.InstrumentID
	PlanID  string
	AsOf    time.Time
	History bool
}

// Book 只读保存调用方提交的公司行为资料，同一实例可并发查询。
type Book struct {
	source string
	plans  map[model.InstrumentID]map[string][]Plan
}

// ErrPlanConflict 表示同一方案存在分支、冲突版本或同项出现不同值。
var ErrPlanConflict = errors.New("conflicting corporate action disclosures")

// PlanError 标明无法确定的方案或项目。RecordID 仅在一项方案下有独立披露记录时填写。
// 通过 errors.As 提取，原始公告不进入错误文本。
type PlanError struct {
	PlanID   string
	RecordID string
	Version  string
	Kind     Kind
	cause    error
}

// Error 不打印原始方案标识、公告或金额。
func (e *PlanError) Error() string { return "corporate action unavailable" }

// Unwrap 保留缺失、时点或版本冲突等原因。
func (e *PlanError) Unwrap() error { return e.cause }

func validateID(id model.InstrumentID) error {
	if err := id.Validate(); err != nil {
		return err
	}
	if id.Market != model.MarketCN || id.Asset != model.AssetStock ||
		(id.Venue != model.VenueXSHG && id.Venue != model.VenueXSHE && id.Venue != model.VenueBJSE) {
		return model.ErrUnsupported
	}
	return nil
}

func (d Disclosure) clone() Disclosure {
	d.Published.At = copyOf(d.Published.At)
	return d
}

func (d Disclosure) disclosure() Disclosure { return d }

func (d Disclosure) validate() error {
	if err := validateID(d.ID); err != nil {
		return err
	}
	if strings.TrimSpace(d.PlanID) == "" || strings.TrimSpace(d.Version) == "" || strings.TrimSpace(d.Reference) == "" {
		return model.ErrInvalidRequest
	}
	return nil
}

func (p Plan) clone() Plan {
	p.Disclosure = p.Disclosure.clone()
	p.Collected = copyOf(p.Collected)
	p.Actions = slices.Clone(p.Actions)
	for i := range p.Actions {
		p.Actions[i] = p.Actions[i].clone()
	}
	return p
}

func (p Plan) validate() error {
	if err := p.Disclosure.validate(); err != nil {
		return err
	}
	if p.Collected != nil && p.Collected.String() == "" {
		return model.ErrInvalidTime
	}
	switch p.Stage {
	case Proposed, Revised, Approved, Postponed, Cancelled:
	case Implemented:
		if len(p.Actions) == 0 {
			return model.ErrInvalidRequest
		}
	default:
		return model.ErrInvalidRequest
	}
	for _, a := range p.Actions {
		if !a.Kind.valid() || a.Dates.validate() != nil || a.Planned.validate() != nil {
			return model.ErrInvalidRequest
		}
		if err := a.Amount.Validate(); err != nil {
			return err
		}
		for _, v := range []*model.Value{a.Price, a.Issued} {
			if v != nil {
				if err := v.Validate(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// NewBook 复制自有来源的完整方案版本。输入顺序不参与选版。
// 精确重复的项目合并一次。跨版本冲突和金额缺口按查询时点定位，避免后续披露污染历史。
func NewBook(source string, plans []Plan) (*Book, error) {
	if len(plans) == 0 {
		return nil, model.ErrInvalidRequest
	}
	b := &Book{source: source, plans: make(map[model.InstrumentID]map[string][]Plan)}
	if err := provenance(source, plans[0].ID, nil).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for _, p := range plans {
		if err := p.validate(); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		p = p.clone()
		slices.SortStableFunc(p.Actions, func(a, b Action) int { return strings.Compare(string(a.Kind), string(b.Kind)) })
		p.Actions = slices.CompactFunc(p.Actions, func(a, b Action) bool { return reflect.DeepEqual(a, b) })
		if b.plans[p.ID] == nil {
			b.plans[p.ID] = make(map[string][]Plan)
		}
		byPlan := b.plans[p.ID]
		// 同一份公告多次取得不算更正，保留最早的已知取得时刻。
		versions := byPlan[p.PlanID]
		i := slices.IndexFunc(versions, func(existing Plan) bool {
			existing.Collected = p.Collected
			return reflect.DeepEqual(existing, p)
		})
		if i >= 0 {
			if p.Collected != nil && (versions[i].Collected == nil || p.Collected.Time().Before(versions[i].Collected.Time())) {
				versions[i].Collected = p.Collected
			}
			continue
		}
		byPlan[p.PlanID] = append(versions, p)
	}
	return b, nil
}

// 只比较当时已知的版本。先找唯一的链尾，再沿完整的替代关系回溯，
// 不按版本号字典序、提交顺序、登记日或旧方案拟定的执行日排序。
func known[T interface{ disclosure() Disclosure }](plans []T, asOf time.Time) ([]T, error) {
	versions := make(map[string]T)
	replaced := make(map[string]bool)
	for _, row := range plans {
		p := row.disclosure()
		ok, err := p.Published.VisibleAt(asOf)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if prev, ok := versions[p.Version]; ok {
			if !reflect.DeepEqual(prev, row) {
				return nil, ErrPlanConflict
			}
			continue
		}
		versions[p.Version] = row
		replaced[p.Replaces] = true
	}
	if len(versions) == 0 {
		return nil, nil
	}
	var head string
	for v := range versions {
		if !replaced[v] {
			if head != "" {
				return nil, ErrPlanConflict
			}
			head = v
		}
	}
	history := make([]T, 0, len(versions))
	for head != "" {
		p := versions[head].disclosure()
		history = append(history, versions[head])
		delete(versions, head)
		if p.Replaces == "" {
			break
		}
		prev, ok := versions[p.Replaces]
		if !ok {
			return nil, ErrPlanConflict
		}
		best, err := model.LatestPublished([]model.VersionTimes{{Published: prev.disclosure().Published}, {Published: p.Published}})
		if err != nil {
			return nil, err
		}
		if best != 1 {
			return nil, ErrPlanConflict
		}
		head = p.Replaces
	}
	if len(versions) != 0 {
		return nil, ErrPlanConflict
	}
	slices.Reverse(history)
	return history, nil
}

func provenance(source string, id model.InstrumentID, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: id.Market, Dates: dates}}
}

func fail[T any](out *model.Result[T], id model.InstrumentID, plan, version string, k Kind, err error) {
	reportFailure(out, id, &PlanError{PlanID: plan, Version: version, Kind: k, cause: err})
}

func reportFailure[T any](out *model.Result[T], id model.InstrumentID, cause *PlanError) {
	kind := model.ErrData
	if errors.Is(cause, model.ErrTimeUncertain) || errors.Is(cause, ErrMissingDate) || errors.Is(cause, ErrMissingBase) || errors.Is(cause, model.ErrNotCovered) {
		kind = model.ErrNotCovered
	}
	object := "plan"
	if cause.Kind != "" {
		object = string(cause.Kind)
	}
	out.Failures = append(out.Failures, model.Failure{Instrument: &id, Object: object, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
}

func finish[T any](out model.Result[T]) (model.Result[T], error) {
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Failed
	}
	return out, out.Err()
}

// Plans 按证券和方案号查询当时已知版本。各方案按方案号排列，方案内按披露顺序排列。
// 缺少每股基数时仍保留整个原始方案，同时报告该项失败。
func (b *Book) Plans(ctx context.Context, q PlanQuery) (model.Result[Plan], error) {
	var out model.Result[Plan]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = provenance(b.source, q.ID, nil)
	byPlan := b.plans[q.ID]
	if len(byPlan) == 0 || (q.PlanID != "" && byPlan[q.PlanID] == nil) {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	for _, name := range planNames(byPlan, q.PlanID) {
		if err := ctx.Err(); err != nil {
			return model.Result[Plan]{}, err
		}
		versions, err := known(byPlan[name], q.AsOf)
		if err != nil {
			fail(&out, q.ID, name, "", "", err)
			continue
		}
		if !q.History && len(versions) > 0 {
			versions = versions[len(versions)-1:]
		}
		for _, p := range versions {
			for i, a := range p.Actions {
				if i > 0 && a.Kind == p.Actions[i-1].Kind {
					fail(&out, q.ID, name, p.Version, a.Kind, ErrPlanConflict)
				} else if err := (&Event{Action: a}).normalize(); err != nil {
					fail(&out, q.ID, name, p.Version, a.Kind, err)
				}
			}
			out.Records = append(out.Records, model.Record[Plan]{Value: p.clone(), Meta: p.metadata(out.Meta)})
		}
	}
	return finish(out)
}

func (p Plan) metadata(parent model.Provenance) *model.Provenance {
	if p.Collected == nil {
		return nil
	}
	parent.Collected = copyOf(p.Collected)
	return &parent
}

func planNames[T any](plans map[string][]T, want string) []string {
	if want != "" {
		return []string{want}
	}
	names := make([]string, 0, len(plans))
	for name := range plans {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
