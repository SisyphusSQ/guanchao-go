// Package meoz 读取调用方已获权的猫爪数据。离线读取、日内库和历史库产品相互独立。
package meoz

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Page 描述一页原始响应。Collected 是调用方实际取得此页的时间。
// 分页产品的 Limit 为零时采用各自默认值。Offset 是原请求的记录偏移量。
// 产品不支持分页时两者均须为零。
type Page struct {
	HTTPStatus int
	Limit      int
	Offset     int
	Collected  model.Instant
}

// ErrPageBoundary 表示非空页未从头读取或已满，无法单独证明查询范围已读完。
var ErrPageBoundary = errors.New("response may span multiple pages")

// ErrNotReady 表示来源尚未准备好结果，不代表历史为空。
var ErrNotReady = errors.New("response not ready")

// rowScope 给出一行所能证明的最细范围及必要字段是否缺失。
// 返回裸码的产品不能在这里猜测场所；缺少日期的记录不虚构覆盖日。
type matrixRow interface {
	rowScope() (id *model.InstrumentID, day model.Date, missing bool)
}

type matrix[T matrixRow] struct {
	source                 string
	fields                 []string
	defaultLimit, maxLimit int
	decode                 func(json.RawMessage, map[string]int) (T, error)
}

func (m matrix[T]) read(r io.Reader, p Page) (model.Result[T], error) {
	var out model.Result[T]
	if p.Limit == 0 {
		p.Limit = m.defaultLimit
	}
	if r == nil || p.Collected.Time().IsZero() || p.Limit < 0 || p.Limit > m.maxLimit || p.Offset < 0 ||
		m.maxLimit == 0 && p.Offset != 0 || p.HTTPStatus < 100 || p.HTTPStatus > 599 {
		return out, model.ErrInvalidRequest
	}
	out.Meta = model.Provenance{
		Source: m.source, Method: model.MethodFile, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Collected: &p.Collected, Coverage: model.Coverage{Market: model.MarketCN},
	}
	fail := func(object string, id *model.InstrumentID, coverage model.Coverage, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Instrument: id, Err: model.NewError(kind, cause), Coverage: coverage})
	}
	stop := func(kind model.ErrorKind, cause error) (model.Result[T], error) {
		out.Completeness = model.Failed
		fail("page", nil, out.Meta.Coverage, kind, cause)
		return out, out.Err()
	}
	if p.HTTPStatus != 200 {
		return stop(statusKind(p.HTTPStatus), nil)
	}
	const maxBytes = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil || len(raw) > maxBytes || !utf8.Valid(raw) {
		return stop(model.ErrParse, nil)
	}
	var envelope struct {
		Code    int
		Message string
		Data    json.RawMessage
	}
	if strictjson.Decode(raw, &envelope) != nil {
		return stop(model.ErrParse, nil)
	}
	if envelope.Code == 1002 {
		return stop(model.ErrNotCovered, ErrNotReady)
	}
	if envelope.Code != 200 {
		return stop(statusKind(envelope.Code), nil)
	}
	var data struct {
		Fields []string
		Items  []json.RawMessage
	}
	if strictjson.Decode(envelope.Data, &data) != nil || data.Items == nil || p.Limit > 0 && len(data.Items) > p.Limit {
		return stop(model.ErrProtocol, nil)
	}
	cols := make(map[string]int, len(data.Fields))
	for i, name := range data.Fields {
		cols[name] = i
	}
	required := m.fields
	if len(data.Fields) != len(required) {
		return stop(model.ErrProtocol, nil)
	}
	for _, key := range required {
		if _, ok := cols[key]; !ok {
			return stop(model.ErrProtocol, nil)
		}
	}
	if len(data.Items) == 0 {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	for i, item := range data.Items {
		row, issue := m.decode(item, cols)
		object := fmt.Sprintf("row.%d", i+1)
		if issue != nil {
			fail(object, nil, out.Meta.Coverage, model.ErrData, issue)
			continue
		}
		id, day, missing := row.rowScope()
		rec := model.Record[T]{Value: row}
		meta := out.Meta
		if day != "" {
			meta.Coverage.Dates = &model.DateRange{Start: day, End: day}
			rec.Meta = &meta
		}
		out.Records = append(out.Records, rec)
		if missing {
			fail(object, id, meta.Coverage, model.ErrNotCovered, nil)
		}
	}
	if p.Offset > 0 || len(data.Items) == p.Limit {
		fail("page", nil, out.Meta.Coverage, model.ErrNotCovered, ErrPageBoundary)
	}
	switch {
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	case len(out.Failures) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Complete
	}
	return out, out.Err()
}

// 来源可能用 HTTP 200 携带业务错误，403 不能仅凭错误文本猜测是额度或权限不足。
func statusKind(code int) model.ErrorKind {
	switch code {
	case 401, 403:
		return model.ErrUnauthorized
	case 422:
		return model.ErrInvalidRequest
	case 429:
		return model.ErrRateLimited
	default:
		return model.ErrProtocol
	}
}

func compactDate(s string) (model.Date, error) {
	if len(s) != 8 {
		return "", model.ErrData
	}
	d, err := model.ParseDate(s[:4] + "-" + s[4:6] + "-" + s[6:])
	if err != nil {
		return "", model.ErrData
	}
	return d, nil
}
