package finance

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Sheet 是一张报表在一个版本中的自有字段。没有取得的表不提交。
type Sheet struct {
	Filing Filing
	Lines  []Line
}

// Book 在财报索引基础上保留每版的字段。建立后可并发查询。
type Book struct {
	index     *Index
	tables    map[editionKey][]Line
	conflicts map[editionKey]bool
}

type editionKey struct {
	seriesKey
	version       string
	reference     string
	disclosed     model.Date
	zone, instant string
}

func tableKey(f Filing) editionKey {
	k := editionKey{seriesKey: seriesKey{f.Report, f.Kind}, version: f.Version, reference: f.Reference, disclosed: f.Published.Day, zone: f.Published.Zone}
	if f.Published.At != nil {
		k.instant = f.Published.At.String()
	}
	return k
}

// NewBook 复制报表。字段错误在查询所选版本时定位，不妨碍读取其他期间或口径。
func NewBook(source string, sheets []Sheet) (*Book, error) {
	filings := make([]Filing, len(sheets))
	for i, s := range sheets {
		filings[i] = s.Filing
	}
	idx, err := NewIndex(source, filings)
	if err != nil {
		return nil, err
	}
	b := &Book{index: idx, tables: make(map[editionKey][]Line), conflicts: make(map[editionKey]bool)}
	for _, s := range sheets {
		k := tableKey(s.Filing)
		if old, ok := b.tables[k]; ok {
			if !slices.Equal(old, s.Lines) {
				b.conflicts[k] = true
			}
			continue
		}
		b.tables[k] = slices.Clone(s.Lines)
	}
	return b, nil
}

// LineIssue 保留不能唯一映射的来源记录，不把字段值写入公共错误。
// Position 为提交的 Lines 中从 1 开始的位置。Reason 为公开错误标签。
type LineIssue struct {
	Position int
	Line     Line
	Reason   string
}

// Statement 是一张已选择具体版本的报表。Items 只含可唯一定位的行。
type Statement struct {
	Filing Filing
	Items  []Item
	Issues []LineIssue
}

// Find 按标准科目和列取值。已披露空项仍返回 Item，未提供的行单独报告。
func (s Statement) Find(account Account, column Column) (Item, error) {
	for _, item := range s.Items {
		if item.Account == account && item.Source.Column == column {
			return item, nil
		}
	}
	for _, issue := range s.Issues {
		if issue.Line.Column == column && (issue.Line.Account == account || issue.Line.Label == account.Label()) {
			if issue.Reason == "conflict" {
				return Item{}, ErrLineConflict
			}
			return Item{}, model.ErrData
		}
	}
	return Item{}, ErrMissingLine
}

func statementFailure(k ReportKey, object string, kind model.ErrorKind, cause error) model.Failure {
	return model.Failure{Instrument: &k.ID, Object: object, Coverage: model.Coverage{Market: k.ID.Market, Dates: &k.Period},
		Err: model.NewError(kind, cause)}
}

func issueReason(err error) string {
	switch {
	case errors.Is(err, ErrUnmapped):
		return "unmapped"
	case errors.Is(err, ErrIncomparable):
		return "period"
	case errors.Is(err, ErrLineConflict):
		return "conflict"
	case errors.Is(err, model.ErrInvalidCurrency), errors.Is(err, model.ErrUnitMismatch), errors.Is(err, model.ErrInvalidUnit):
		return "unit"
	default:
		return "value"
	}
}

// Statement 查询一张表。部分字段无法采用时，可同时检查成功项目和原始冲突行。
// 缺报、没有字段、尚未发布和真实的零金额分别处理。
func (b *Book) Statement(ctx context.Context, q FilingQuery) (model.Result[Statement], error) {
	chosen, err := b.index.Lookup(ctx, q)
	result := model.Result[Statement]{Meta: chosen.Meta, Completeness: chosen.Completeness, Failures: chosen.Failures}
	if err != nil || len(chosen.Records) == 0 {
		return result, err
	}
	f := chosen.Records[0].Value
	key := tableKey(f)
	if b.conflicts[key] {
		result.Completeness = model.Failed
		result.Failures = []model.Failure{statementFailure(q.Report, string(q.Kind), model.ErrData, ErrFilingConflict)}
		return result, result.Err()
	}
	lines := b.tables[key]
	if len(lines) == 0 {
		result.Completeness = model.NotCovered
		return result, result.Err()
	}
	s := Statement{Filing: f}
	// 两条相同名称或科目在同列出现时，不能先入为主地选择第一行。
	type slot struct {
		column  Column
		account Account
	}
	type name struct {
		column Column
		label  string
	}
	seen := make(map[slot]int)
	names := make(map[name]int)
	items := make([]Item, len(lines))
	problems := make([]error, len(lines))
	for i, line := range lines {
		if err := ctx.Err(); err != nil {
			return model.Result[Statement]{}, err
		}
		item, err := mapItem(f, line)
		items[i], problems[i] = item, err
		label := name{line.Column, line.Label}
		if prev, ok := names[label]; ok && line.Label != "" {
			problems[prev], problems[i] = ErrLineConflict, ErrLineConflict
		} else {
			names[label] = i
		}
		code := item.Account
		if code == "" {
			code = line.Account
		}
		if code != "" {
			k := slot{line.Column, code}
			if prev, ok := seen[k]; ok {
				problems[prev], problems[i] = ErrLineConflict, ErrLineConflict
			} else {
				seen[k] = i
			}
		}
	}
	for i, err := range problems {
		if err == nil {
			s.Items = append(s.Items, items[i])
			continue
		}
		reason := issueReason(err)
		s.Issues = append(s.Issues, LineIssue{Position: i + 1, Line: lines[i], Reason: reason})
		object := fmt.Sprintf("%s.%d.%s", q.Kind, i+1, reason)
		result.Failures = append(result.Failures, statementFailure(q.Report, object, model.ErrData, err))
	}
	if len(s.Issues) != 0 {
		result.Completeness = model.Partial
	}
	result.Records = []model.Record[Statement]{{Value: s}}
	return result, result.Err()
}
