package heat

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Kind 分开查询概念命中、题材与来源给出的涨停原因，三者不能互为补值。
type Kind string

const (
	Concept     Kind = "concept"
	Theme       Kind = "theme"
	LimitReason Kind = "limit_reason"
)

func (k Kind) valid() bool { return k == Concept || k == Theme || k == LimitReason }

// Attribution 表示标签提供者所声明的产生方式。
type Attribution string

const (
	Editorial   Attribution = "editorial"
	Algorithm   Attribution = "algorithm"
	Unspecified Attribution = "unspecified"
)

// BoardRef 指向已确认的分类体系、版本与节点，不从标签文字匹配板块名称。
type BoardRef struct {
	Key  sector.Key
	Code string
}

// Tag 仅保存获准使用的短标签。By 为已知署名或算法标识，未知时留空。
type Tag struct {
	Text        string
	Attribution Attribution
	By          string
	Board       *BoardRef
}

// LabelSet 是某一版本中单只股票、单一业务日、单一类别的全部已知标签。
type LabelSet struct {
	Header
	ID   security.ID
	Kind Kind
	Rows []Tag
}

func (s *LabelSet) prepare() error {
	if strings.TrimSpace(string(s.ID)) == "" || !s.Kind.valid() {
		return model.ErrData
	}
	if err := s.Header.prepare(len(s.Rows), s.Rows != nil); err != nil {
		return err
	}
	for _, t := range s.Rows {
		if strings.TrimSpace(t.Text) == "" || t.Attribution != Editorial && t.Attribution != Algorithm && t.Attribution != Unspecified {
			return model.ErrData
		}
		if b := t.Board; b != nil {
			k := b.Key
			if k.Market != model.MarketCN || strings.TrimSpace(k.System) == "" || strings.TrimSpace(k.Version) == "" ||
				strings.TrimSpace(b.Code) == "" || k.Kind != sector.Concept && k.Kind != sector.Industry && k.Kind != sector.Region {
				return model.ErrData
			}
		}
	}
	return nil
}

// LabelQuery 按业务日和信息截止时刻回查一只证券。Source 指原始渠道命名空间。
// Source 为空时逐版返回文件中的可见渠道，不推断其他来源的覆盖。
type LabelQuery struct {
	ID     security.ID
	Day    model.Date
	Kind   Kind
	Source string
	AsOf   time.Time
}

// Membership 是在板块档案中独立核对的结果。只有完整档案中 Paths 为空才能确认未归属。
type Membership struct {
	Source string
	sector.Header
	Paths  []sector.Path
	Issues []sector.Issue
}

// Label 保留原始标签。Membership 为 nil 时未引用板块或无法核对，不能从文字推断归属。
type Label struct {
	Tag
	Membership *Membership
}

// LabelView 对应一份可见的标签集合，Rows 保持来源顺序。
type LabelView struct {
	Header
	ID         security.ID
	Kind       Kind
	Instrument *model.InstrumentID
	Rows       []Label
}

func (idx *Index) membership(ctx context.Context, q LabelQuery, b BoardRef, inst model.InstrumentID) (*Membership, error) {
	if idx.boards == nil {
		return nil, model.ErrNotCovered
	}
	r, err := idx.boards.Members(ctx, sector.Query{Day: q.Day, AsOf: q.AsOf, ID: q.ID, Key: b.Key, Code: b.Code})
	if len(r.Records) == 0 {
		return nil, err
	}
	v := r.Records[0].Value
	m := &Membership{Source: r.Meta.Source, Header: v.Header, Issues: v.Issues}
	if len(v.Members) > 0 {
		if v.Members[0].Instrument != inst {
			return nil, model.NewError(model.ErrData, model.ErrAmbiguousCode)
		}
		m.Paths = v.Members[0].Paths
	}
	return m, err
}

// Labels 返回各版本原报标签，以及按相同业务日、可知时点核实的身份和板块。
// 不将不同来源合并，不从新闻标题提取标签，不以旧版替代缺失的涨停原因。
func (idx *Index) Labels(ctx context.Context, q LabelQuery) (model.Result[LabelView], error) {
	if strings.TrimSpace(string(q.ID)) == "" || !q.Kind.valid() || q.Day.Validate() != nil || q.AsOf.IsZero() ||
		q.Source != "" && metadata(q.Source, nil).Validate() != nil {
		return model.Result[LabelView]{}, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return model.Result[LabelView]{}, err
	}
	out := model.Result[LabelView]{Meta: metadata(idx.source, &model.DateRange{Start: q.Day, End: q.Day})}
	var inst *model.InstrumentID
	var identityErr error
	for _, set := range idx.labels[q.ID] {
		source := set.Origin.ID.Namespace
		if set.Day != q.Day || set.Kind != q.Kind || q.Source != "" && q.Source != source {
			continue
		}
		fail := func(err error) {
			kind := model.ErrNotCovered
			if errors.Is(err, model.ErrUnauthorized) {
				kind = model.ErrUnauthorized
			}
			if errors.Is(err, model.ErrData) {
				kind = model.ErrData
			}
			out.Failures = append(out.Failures, model.Failure{Object: source, Coverage: out.Meta.Coverage, Err: model.NewError(kind, err)})
		}
		if err := set.available(q.AsOf); err != nil {
			// 未来的补发或新版不改变当时可见集合及其完整性。
			if errors.Is(err, model.ErrTimeUncertain) || errors.Is(err, model.ErrUnauthorized) {
				fail(err)
			}
			continue
		}
		if len(out.Records) == 0 {
			inst, identityErr = idx.resolve(ctx, q.ID, q.Day, q.AsOf)
		}
		if identityErr != nil {
			fail(identityErr)
		}
		if gap := set.Status.gap(); gap != nil {
			fail(gap)
		}
		view := LabelView{Header: set.Header.clone(), ID: set.ID, Kind: set.Kind, Instrument: copyOf(inst),
			Rows: make([]Label, len(set.Rows))}
		for i, t := range set.Rows {
			if err := ctx.Err(); err != nil {
				return model.Result[LabelView]{}, err
			}
			t.Board = copyOf(t.Board)
			view.Rows[i].Tag = t
			if t.Board != nil && inst != nil {
				m, err := idx.membership(ctx, q, *t.Board, *inst)
				if err != nil {
					fail(err)
				}
				view.Rows[i].Membership = m
			}
		}
		out.Records = append(out.Records, model.Record[LabelView]{Value: view})
	}
	if err := ctx.Err(); err != nil {
		return model.Result[LabelView]{}, err
	}
	switch {
	case len(out.Records) == 0 && len(out.Failures) == 0:
		out.Completeness = model.NotCovered
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	case len(out.Failures) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Complete
	}
	return out, out.Err()
}
