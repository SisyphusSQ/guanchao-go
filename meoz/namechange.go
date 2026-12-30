// Package meoz 离线读取调用方已获权取得的猫爪数据响应。包内不请求远端或管理凭据。
package meoz

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// Page 描述一页原始响应。Collected 是调用方实际取得此页的时间。
// Limit 为零时使用文档默认的 500 条。Offset 是原请求的记录偏移量。
type Page struct {
	HTTPStatus int
	Limit      int
	Offset     int
	Collected  model.Instant
}

// NameChange 保留 namechange 原始名称段。空日期、nil 名称或原因均表示来源未提供。
// 公告日不能代替生效日，缺少结束日也不能据此认定该名称至今有效。
type NameChange struct {
	ID        model.InstrumentID
	Code      string // 完整来源代码，含场所后缀。
	Zone      string // 境内股票业务日期，按上海时区解释。
	Name      *string
	Start     model.Date `json:",omitempty"`
	End       model.Date `json:",omitempty"`
	Announced model.Date `json:",omitempty"`
	Reason    *string
}

// ErrPageBoundary 表示非空页未从头读取或已满，无法单独证明查询范围已读完。
var ErrPageBoundary = errors.New("name history may span multiple pages")

// ErrNotReady 表示来源尚未准备好结果，不代表历史为空。
var ErrNotReady = errors.New("name history not ready")

// ReadNameChanges 只读取具有默认七列的 namechange 响应，列序可变。
// Complete 仅表示本次查询的名称段字段完整且未碰到分页边界，不承诺证券历史无缺口。
// 对空返回保留 NotCovered。部分结果的错误对象 row.N 按本页从 1 开始定位。
func ReadNameChanges(r io.Reader, p Page) (model.Result[NameChange], error) {
	var out model.Result[NameChange]
	if p.Limit == 0 {
		p.Limit = 500
	}
	if r == nil || p.Collected.Time().IsZero() || p.Limit < 1 || p.Limit > 2000 || p.Offset < 0 || p.HTTPStatus < 100 || p.HTTPStatus > 599 {
		return out, model.ErrInvalidRequest
	}
	out.Meta = model.Provenance{
		Source: "meoz.namechange", Method: model.MethodFile, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Collected: &p.Collected, Coverage: model.Coverage{Market: model.MarketCN},
	}
	fail := func(object string, id *model.InstrumentID, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Instrument: id, Err: model.NewError(kind, cause), Coverage: out.Meta.Coverage})
	}
	stop := func(kind model.ErrorKind, cause error) (model.Result[NameChange], error) {
		out.Completeness = model.Failed
		fail("page", nil, kind, cause)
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
	if strictjson.Decode(envelope.Data, &data) != nil || data.Items == nil || len(data.Items) > p.Limit {
		return stop(model.ErrProtocol, nil)
	}
	cols := make(map[string]int, len(data.Fields))
	for i, name := range data.Fields {
		cols[name] = i
	}
	required := []string{"code", "symbol", "name", "start_date", "end_date", "ann_date", "change_reason"}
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
		row, issue := decodeName(item, cols)
		object := fmt.Sprintf("row.%d", i+1)
		if issue != nil {
			fail(object, nil, model.ErrData, issue)
			continue
		}
		out.Records = append(out.Records, model.Record[NameChange]{Value: row})
		if row.Name == nil || row.Start == "" || row.End == "" || row.Announced == "" {
			fail(object, &row.ID, model.ErrNotCovered, nil)
		}
	}
	if p.Offset > 0 || len(data.Items) == p.Limit {
		fail("page", nil, model.ErrNotCovered, ErrPageBoundary)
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

func decodeName(raw json.RawMessage, cols map[string]int) (NameChange, error) {
	var values []*string
	var out NameChange
	if json.Unmarshal(raw, &values) != nil || len(values) != len(cols) {
		return out, model.ErrData
	}
	code, symbol := values[cols["code"]], values[cols["symbol"]]
	if code == nil || symbol == nil {
		return out, model.ErrInvalidInstrumentID
	}
	_, venue, _ := strings.Cut(*code, ".")
	id, err := stocklist.ID(*code, venue, *symbol)
	if err != nil {
		return out, err
	}
	out = NameChange{ID: id, Code: *code, Zone: "Asia/Shanghai", Name: values[cols["name"]], Reason: values[cols["change_reason"]]}
	if out.Name != nil && strings.TrimSpace(*out.Name) == "" {
		return out, model.ErrData
	}
	for _, field := range []struct {
		key string
		dst *model.Date
	}{
		{"start_date", &out.Start}, {"end_date", &out.End}, {"ann_date", &out.Announced},
	} {
		s := values[cols[field.key]]
		if s == nil {
			continue
		}
		if len(*s) != 8 {
			return out, model.ErrData
		}
		*field.dst, err = model.ParseDate((*s)[:4] + "-" + (*s)[4:6] + "-" + (*s)[6:])
		if err != nil {
			return out, model.ErrData
		}
	}
	if out.End != "" && out.End < out.Start {
		return out, model.ErrData
	}
	return out, nil
}
