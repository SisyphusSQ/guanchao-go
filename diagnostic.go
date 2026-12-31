package guanchao

import (
	"errors"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// RecordQuality 是来源明示的版本和定稿状态。Final 为空时未知，不能从取数时刻推断。
// Missing 只列出按产品契约确实缺报的公开字段名。缺数原因仍保存在业务记录中。
type RecordQuality struct {
	Version string   `json:"version,omitempty"`
	Final   *bool    `json:"final,omitempty"`
	Missing []string `json:"missing,omitempty"`
}

// QualityProvider 是记录类型的可选能力。只返回公开的版本和字段标识，不读来源。
type QualityProvider interface{ RecordQuality() RecordQuality }

// RecordDiagnostic 以原序号对应结果中的记录，已应用单行覆盖的出处，不含业务值。
type RecordDiagnostic struct {
	Meta model.Provenance `json:"meta"`
	RecordQuality
}

// QueryIssue 定位失败环节，不含原始错误、证券清单、地址或请求体。
type QueryIssue struct {
	Stage    string            `json:"stage"`
	Coverage model.Coverage    `json:"coverage"`
	Field    string            `json:"field,omitempty"`
	Kinds    []model.ErrorKind `json:"kinds"`
}

// Diagnostic 是查询的公开诊断。PageOnly 为真时，State 仅描述本页。
// Empty 只用于已确认完整的整次空查询。没有有效结果时 State 为空，查看 Issues。
type Diagnostic struct {
	Source    string             `json:"source"`
	Method    model.Method       `json:"method"`
	Requested Scope              `json:"requested"`
	State     model.Completeness `json:"state,omitempty"`
	PageOnly  bool               `json:"page_only,omitempty"`
	More      bool               `json:"more,omitempty"`
	Empty     bool               `json:"empty"`
	Truncated bool               `json:"truncated,omitempty"`
	Meta      *model.Provenance  `json:"meta,omitempty"`
	Records   []RecordDiagnostic `json:"records,omitempty"`
	Kinds     []model.ErrorKind  `json:"kinds,omitempty"`
	Issues    []QueryIssue       `json:"issues,omitempty"`
}

func copyCoverage(c model.Coverage) model.Coverage {
	return Scope{Market: c.Market, Dates: c.Dates, Times: c.Times}.clone().coverage()
}

func copyMeta(p model.Provenance) model.Provenance {
	p.Coverage = copyCoverage(p.Coverage)
	if p.Delay != nil {
		d := *p.Delay
		p.Delay = &d
	}
	if p.Collected != nil {
		t := *p.Collected
		p.Collected = &t
	}
	return p
}

func issueFor(err error, coverage model.Coverage) QueryIssue {
	i := QueryIssue{Stage: "query", Coverage: copyCoverage(coverage), Kinds: model.ErrorKinds(err)}
	var field interface{ FieldName() string }
	if errors.As(err, &field) && !nilImplementation(field) {
		if label := field.FieldName(); publicName.MatchString(label) {
			i.Field = label
		}
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) && httpErr != nil {
		switch httpErr.Stage {
		case HTTPPrepare, HTTPWait, HTTPMissingCredentials, HTTPCredentials, HTTPTransport, HTTPStatus, HTTPRead:
			i.Stage = string(httpErr.Stage)
			return i
		}
	}
	switch {
	case errors.Is(err, ErrCursor), errors.Is(err, ErrPageLimit), errors.Is(err, ErrRepeatedPage), errors.Is(err, ErrTruncated), errors.Is(err, ErrSnapshotChanged), errors.Is(err, ErrKeyConflict):
		i.Stage = "pagination"
	case errors.Is(err, model.ErrUnsupported), errors.Is(err, model.ErrInvalidRequest):
		i.Stage = "request"
	case errors.Is(err, model.ErrUnauthorized):
		i.Stage = "authorization"
	case errors.Is(err, model.ErrParse):
		i.Stage = "parse"
	case errors.Is(err, model.ErrData), errors.Is(err, model.ErrInvalidResult):
		i.Stage = "validation"
	}
	return i
}

// Diagnose 按实际查询范围汇总整次 Query 的结果与返回错误，不调用适配器。
// 使用 QueryPage 时应调用 Page.Diagnose，不能将原始页作为整窗传入。
func Diagnose[T any](sel Selection, scope Scope, r model.Result[T], queryErr error) (Diagnostic, error) {
	if !publicName.MatchString(sel.Source) || !validMethod(sel.Method) || scope.validate() != nil {
		return Diagnostic{}, model.ErrInvalidRequest
	}
	d := Diagnostic{Source: sel.Source, Method: sel.Method, Requested: scope.clone(), Truncated: errors.Is(queryErr, ErrTruncated)}
	if r.Completeness == "" && queryErr != nil && len(r.Records) == 0 && len(r.Failures) == 0 {
		d.Kinds = model.ErrorKinds(queryErr)
		d.Issues = []QueryIssue{issueFor(queryErr, scope.coverage())}
		return d, nil
	}
	if r.Validate() != nil || !matchesRequest(r, sel, scope) {
		return Diagnostic{}, model.ErrInvalidResult
	}
	meta := copyMeta(r.Meta)
	d.Meta = &meta
	d.State = r.Completeness
	d.Empty = queryErr == nil && r.Empty()
	for _, row := range r.Records {
		info := RecordDiagnostic{Meta: meta}
		if row.Meta != nil {
			info.Meta = copyMeta(*row.Meta)
		}
		if provider, ok := any(row.Value).(QualityProvider); ok && !nilImplementation(provider) {
			q := provider.RecordQuality()
			if q.Version != "" && (len(q.Version) > 64 || !grainName.MatchString(q.Version)) {
				return Diagnostic{}, model.ErrInvalidResult
			}
			for _, label := range q.Missing {
				if !publicName.MatchString(label) {
					return Diagnostic{}, model.ErrInvalidResult
				}
			}
			q.Missing = slices.Clone(q.Missing)
			if q.Final != nil {
				final := *q.Final
				q.Final = &final
			}
			info.RecordQuality = q
		}
		d.Records = append(d.Records, info)
	}
	for _, f := range r.Failures {
		d.Truncated = d.Truncated || errors.Is(f.Err, ErrTruncated)
		d.Issues = append(d.Issues, issueFor(f.Err, f.Coverage))
	}
	combined := errors.Join(queryErr, r.Err())
	d.Kinds = model.ErrorKinds(combined)
	if len(r.Failures) == 0 && combined != nil {
		d.Issues = append(d.Issues, issueFor(combined, scope.coverage()))
	}
	return d, nil
}

// Diagnose 标记结果来自单页，不导出游标、快照或未脱敏错误。
// 只要来源仍有后续，整窗就不能判定为完整。
func (p Page[T]) Diagnose(sel Selection, scope Scope, err error) (Diagnostic, error) {
	d, e := Diagnose(sel, scope, p.Result, err)
	if e != nil {
		return Diagnostic{}, e
	}
	d.PageOnly = true
	d.Empty = false
	d.More = p.Next != "" || p.Info.More
	d.Truncated = d.Truncated || p.truncated()
	return d, nil
}
