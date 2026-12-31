package meoz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// HistoryQuery 查询指定自然日的全部保留版本。Limit 每页 1 至 2000 条，
// MaxPages 是调用方为本次读取明确预留的正整数页数预算。
type HistoryQuery struct {
	Day             model.Date
	Limit, MaxPages int
}

func (q HistoryQuery) scope() (guanchao.Scope, error) {
	if q.Day.Validate() != nil || q.Limit < 1 || q.Limit > 2000 || q.MaxPages < 1 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := historyScope
	s.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return s, nil
}

// HistoryPage 是同一次历史库查询中调用方已获权取得的一页，按原请求填写 Limit 与 Offset。
type HistoryPage struct {
	Page
	Body io.Reader
}

// HistoryPosition 保存服务端回报的分页边界。Row 为页内行号，从 1 开始。
// Offset 不能作为跨批次续点，Total 也不证明源头全量。
type HistoryPosition struct {
	Offset, Limit, Total, Row int
}

type historyRow struct {
	HistoryPosition
	day    model.Date
	values []json.RawMessage
	cols   map[string]int
}

func (r historyRow) get(name string) json.RawMessage { return r.values[r.cols[name]] }

func (r historyRow) text(name string) string {
	var v string
	if json.Unmarshal(r.get(name), &v) != nil || strings.TrimSpace(v) == "" {
		return ""
	}
	return v
}

func (r historyRow) symbol() string {
	s := r.text("symbol")
	if len(s) != 6 || strings.Trim(s, "0123456789") != "" {
		return ""
	}
	return s
}

type historyData struct {
	Fields               []string
	Items                []json.RawMessage
	Limit, Offset, Total *int
}

func parseHistory(raw []byte) (historyData, error) {
	var envelope struct {
		Code int
		Data json.RawMessage
	}
	var data historyData
	if strictjson.DecodeExtensible(raw, &envelope) != nil {
		return data, model.ErrParse
	}
	switch envelope.Code {
	case 200:
	case 1002:
		return data, model.NewError(model.ErrNotCovered, ErrNotReady)
	default:
		return data, statusKind(envelope.Code)
	}
	if json.Unmarshal(envelope.Data, &data) != nil || data.Items == nil || data.Offset == nil || data.Total == nil || data.Limit == nil {
		return data, model.ErrProtocol
	}
	return data, nil
}

func (h historyProduct[T]) columns(fields []string, method model.Method) map[string]int {
	cols := make(map[string]int, len(fields))
	for i, name := range fields {
		if _, ok := cols[name]; ok {
			return nil
		}
		cols[name] = i
	}
	required := strings.Split(h.fields, ",")
	for _, name := range required {
		if _, ok := cols[name]; !ok {
			return nil
		}
	}
	// 历史文件可能使用默认列，摘要不进入结果。
	if len(cols) != len(required) {
		_, summary := cols["summary"]
		if method != model.MethodFile || h.product != CompanyAnnouncements || len(cols) != len(required)+1 || !summary {
			return nil
		}
	}
	return cols
}

func (h historyProduct[T]) read(ctx context.Context, q HistoryQuery, pages []HistoryPage) (model.Result[T], error) {
	if _, err := q.scope(); err != nil || len(pages) == 0 || len(pages) > q.MaxPages {
		return model.Result[T]{}, model.ErrInvalidRequest
	}
	i := 0
	out := h.collect(ctx, q, model.MethodFile, func(offset int) ([]byte, model.Instant, error) {
		if i == len(pages) {
			return nil, model.Instant{}, model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
		}
		p := pages[i]
		i++
		if p.Limit != q.Limit || p.Offset != offset || p.Collected.Time().IsZero() || p.HTTPStatus < 100 || p.HTTPStatus > 599 {
			return nil, model.Instant{}, model.ErrInvalidRequest
		}
		if p.HTTPStatus != 200 {
			return nil, p.Collected, statusKind(p.HTTPStatus)
		}
		if p.Body == nil {
			return nil, p.Collected, model.ErrInvalidRequest
		}
		const max = 8 << 20
		b, err := io.ReadAll(io.LimitReader(p.Body, max+1))
		if err != nil || len(b) > max || !utf8.Valid(b) {
			return nil, p.Collected, model.ErrParse
		}
		return b, p.Collected, nil
	})
	if i < len(pages) && len(out.Failures) == 0 {
		return model.Result[T]{}, model.ErrInvalidRequest
	}
	return out, out.Err()
}

func historyKind(err error) model.ErrorKind {
	if errors.Is(err, context.Canceled) {
		return model.ErrCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return model.ErrTimeout
	}
	var problem *model.QueryError
	if errors.As(err, &problem) {
		return problem.Kind
	}
	var k model.ErrorKind
	if errors.As(err, &k) {
		return k
	}
	return model.ErrTransport
}

type historyFetch func(offset int) ([]byte, model.Instant, error)

func (h historyProduct[T]) collect(ctx context.Context, q HistoryQuery, method model.Method, get historyFetch) model.Result[T] {
	s, _ := q.scope()
	source := Source
	if method == model.MethodFile {
		source += "." + string(h.product)
	}
	meta := model.Provenance{Source: source, Method: method, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: s.Market, Dates: s.Dates}}
	out := model.Result[T]{Meta: meta, Completeness: model.Complete}
	total, offset := -1, 0
	fail := func(object string, err error) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Coverage: meta.Coverage, Err: model.NewError(historyKind(err), err)})
	}
	stop := func(err error) {
		if offset > 0 && !errors.Is(err, guanchao.ErrTruncated) {
			err = errors.Join(err, guanchao.ErrTruncated)
		}
		fail(fmt.Sprintf("offset.%d", offset), err)
	}
	seen := map[[sha256.Size]byte]bool{}
	for page := 0; ; page++ {
		if err := ctx.Err(); err != nil {
			stop(err)
			break
		}
		if page == q.MaxPages {
			stop(model.NewError(model.ErrNotCovered, guanchao.ErrPageLimit))
			break
		}
		raw, at, err := get(offset)
		if !at.Time().IsZero() {
			out.Meta.Collected = &at
		}
		if err != nil {
			stop(err)
			break
		}
		d, err := parseHistory(raw)
		if err != nil {
			stop(err)
			break
		}
		cols := h.columns(d.Fields, method)
		if cols == nil || *d.Offset != offset || *d.Limit != q.Limit || *d.Total < 0 || len(d.Items) > q.Limit {
			stop(model.ErrProtocol)
			break
		}
		if total != -1 && total != *d.Total {
			stop(model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged))
			break
		}
		total = *d.Total
		if len(d.Items) > total-offset {
			stop(model.ErrProtocol)
			break
		}
		// 不用标题或正文散列合并行。整页完全相同时无法证明偏移生效，保留两页并报疑。
		b, _ := json.Marshal([]any{d.Fields, d.Items})
		key := sha256.Sum256(b)
		for i, item := range d.Items {
			row := historyRow{HistoryPosition: HistoryPosition{Offset: offset, Limit: q.Limit, Total: total, Row: i + 1}, day: q.Day, cols: cols}
			obj := fmt.Sprintf("row.%d", offset+i+1)
			if json.Unmarshal(item, &row.values) != nil || len(row.values) != len(cols) {
				fail(obj, model.ErrProtocol)
				continue
			}
			v, err := h.decode(row)
			if err != nil {
				fail(obj, model.NewError(model.ErrData, err))
				continue
			}
			pageMeta := out.Meta
			out.Records = append(out.Records, model.Record[T]{Value: v, Meta: &pageMeta})
		}
		if seen[key] {
			stop(model.NewError(model.ErrProtocol, guanchao.ErrRepeatedPage))
			break
		}
		seen[key] = true
		offset += len(d.Items)
		if offset == total {
			break
		}
		if len(d.Items) < q.Limit {
			stop(model.NewError(model.ErrNotCovered, guanchao.ErrTruncated))
			break
		}
	}
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return out
}
