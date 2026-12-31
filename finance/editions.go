package finance

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Edition 是同一主体和会计口径的一版正式报告。公告身份由获权来源提供。
// Replaces 为被修订的公告身份。Effective 单独记载实际生效依据，未知时留空，
// 不用于推断披露时间。Collected 取不晚于截止时间的首次采集，未知时为 nil。
// Tables 只列这一版已实际确认的报表种类。
type Edition struct {
	Issuer    string
	Report    ReportKey
	Stage     Stage
	Notice    content.Origin
	Replaces  content.ID
	Effective model.Publication
	Collected *model.Instant `json:",omitempty"`
	Tables    []Kind
}

func (e Edition) validate() error {
	if err := e.Report.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(e.Issuer) == "" || e.Stage != Formal || e.Notice.Validate() != nil || e.Collected != nil && e.Collected.String() == "" ||
		e.Replaces != (content.ID{}) && (e.Replaces.Validate() != nil || e.Replaces == e.Notice.ID) {
		return model.ErrData
	}
	if e.Effective != (model.Publication{}) {
		if _, err := e.Effective.DatesIn("UTC"); err != nil {
			return err
		}
	}
	for i, k := range e.Tables {
		if !k.valid() || slices.Contains(e.Tables[:i], k) {
			return model.ErrData
		}
	}
	return nil
}

func copyDisclosure(p model.Publication) model.Publication {
	if p.At != nil {
		at := *p.At
		p.At = &at
	}
	return p
}

func (e Edition) clone() Edition {
	e.Tables = slices.Clone(e.Tables)
	if e.Collected != nil {
		t := *e.Collected
		e.Collected = &t
	}
	e.Notice.Published = copyDisclosure(e.Notice.Published)
	e.Effective = copyDisclosure(e.Effective)
	return e
}

func editionInfo(e Edition) (string, string, model.Publication) {
	var parent string
	if e.Replaces != (content.ID{}) {
		parent = e.Replaces.Key()
	}
	return e.Notice.ID.Key(), parent, e.Notice.Published
}

// Filing 给已确认的报表绑定公告复合键，供 NewBook 或 NewIndex 使用。
// 未在这版重新确认的表不能沿用旧版内容。
func (e Edition) Filing(kind Kind) (Filing, error) {
	if err := e.validate(); err != nil {
		return Filing{}, err
	}
	if !kind.valid() {
		return Filing{}, model.ErrInvalidRequest
	}
	if !slices.Contains(e.Tables, kind) {
		return Filing{}, ErrMissingStatement
	}
	id, previous, published := editionInfo(e)
	var times []model.Instant
	if e.Collected != nil {
		times = []model.Instant{*e.Collected}
	}
	return Filing{Report: e.Report, Kind: kind, Version: id, Replaces: previous, Reference: id,
		Published: copyDisclosure(published), Collected: times}, nil
}

// EditionQuery 在指定的信息时点查询主体和报告口径。没有隐含的当前时间。
type EditionQuery struct {
	Issuer string
	Report ReportKey
	AsOf   time.Time
}

// EditionHistory 按首次披露到最新可知版本的顺序列出正式报告。
// 缺初版时仍保留有依据的更正及其前件身份，明确标记部分结果。
// Notice 和 Replaces 可分别取自经核对的 disclosure.Record.Origin 和 Parent。
// 调用方负责核实公告类别、版本关联和各表内容，不按标题或预约日期猜测。
func EditionHistory(ctx context.Context, source string, rows []Edition, q EditionQuery) (model.Result[Edition], error) {
	var out model.Result[Edition]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if strings.TrimSpace(q.Issuer) == "" || q.AsOf.IsZero() || q.Report.Validate() != nil {
		return out, model.ErrInvalidRequest
	}
	out.Meta = origin(source, q.Report)
	if err := out.Meta.Validate(); err != nil {
		return model.Result[Edition]{}, err
	}
	var series []Edition
	seen := make(map[content.ID]int)
	for _, e := range rows {
		if err := ctx.Err(); err != nil {
			return model.Result[Edition]{}, err
		}
		if e.Report != q.Report || e.Issuer != q.Issuer {
			continue
		}
		if err := e.validate(); err != nil {
			return model.Result[Edition]{}, model.NewError(model.ErrData, err)
		}
		// 同一公告重复取得时仅保存截止前最早的采集事实。其余依据不同则保留给可见版本冲突检查。
		if e.Collected != nil && e.Collected.Time().After(q.AsOf) {
			e.Collected = nil
		}
		if i, exists := seen[e.Notice.ID]; exists {
			a, b := series[i], e
			a.Collected, b.Collected = nil, nil
			if reflect.DeepEqual(a, b) {
				if e.Collected != nil && (series[i].Collected == nil || e.Collected.Time().Before(series[i].Collected.Time())) {
					series[i].Collected = e.Collected
				}
				continue
			}
		} else {
			seen[e.Notice.ID] = len(series)
		}
		series = append(series, e)
	}
	order, err := disclosureOrder(series, q.AsOf, "", editionInfo)
	switch {
	case errors.Is(err, model.ErrNotCovered):
		out.Completeness = model.NotCovered
	case err != nil:
		kind := model.ErrData
		if errors.Is(err, model.ErrTimeUncertain) {
			kind = model.ErrNotCovered
		}
		out.Completeness = model.Failed
		out.Failures = []model.Failure{statementFailure(q.Report, "edition", kind, err)}
	default:
		out.Completeness = model.Complete
		for _, i := range order {
			e := series[i].clone()
			meta := out.Meta
			meta.Collected = e.Collected
			out.Records = append(out.Records, model.Record[Edition]{Meta: &meta, Value: e})
		}
		if len(order) > 0 && series[order[0]].Replaces != (content.ID{}) {
			out.Completeness = model.Partial
			out.Failures = []model.Failure{statementFailure(q.Report, "predecessor", model.ErrNotCovered, model.ErrNotCovered)}
		}
	}
	return out, out.Err()
}
