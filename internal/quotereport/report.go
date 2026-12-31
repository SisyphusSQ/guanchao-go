// Package quotereport 为单券原报保留数据时间、接收时间及独立字段缺口。
package quotereport

import (
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Received 在读取完成后记录实际时刻，拒绝非 JSON 响应。
func Received(r guanchao.HTTPResponse) (model.Instant, error) {
	return ReceivedAs(r, "application/json")
}

// ReceivedAs 校验指定产品允许的媒体类型和 UTF-8。具体报文仍由产品解码器验证。
func ReceivedAs(r guanchao.HTTPResponse, media ...string) (model.Instant, error) {
	now := time.Now().UTC()
	content, params, err := mime.ParseMediaType(r.ContentType)
	if r.StatusCode != http.StatusOK || err != nil || !slices.Contains(media, content) ||
		params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return model.Instant{}, model.ErrProtocol
	}
	if !utf8.Valid(r.Body) {
		return model.Instant{}, model.ErrParse
	}
	return model.ParseInstant(now.Format(time.RFC3339Nano))
}

// Page 只将原报日期用于覆盖。缺时刻、昨收或量额口径时保留其余独立字段。
func Page(source string, v stock.ReportedQuote) (guanchao.Page[stock.ReportedQuote], error) {
	var p guanchao.Page[stock.ReportedQuote]
	v.Zone = "Asia/Shanghai"
	local, err := model.DateAt(v.Received.Time(), v.Zone)
	if err != nil || v.Date.Validate() != nil || v.Date > local {
		return p, model.NewError(model.ErrData, model.ErrInvalidTime)
	}
	precision := model.PrecisionDate
	if v.At != nil {
		if v.At.Time().After(v.Received.Time()) {
			return p, model.NewError(model.ErrData, model.ErrInvalidTime)
		}
		precision = model.PrecisionMillisecond
	}
	r := &p.Result
	cov := model.Coverage{Market: v.ID.Market, Dates: &model.DateRange{Start: v.Date, End: v.Date}}
	r.Meta = model.Provenance{Source: source, Origin: model.OriginRaw, Method: model.MethodOnline, Coverage: cov, Collected: &v.Received, Precision: precision}
	r.Records = []model.Record[stock.ReportedQuote]{{Value: v}}
	r.Completeness = model.Complete
	fail := func(name string, kind model.ErrorKind, cause error) {
		r.Completeness = model.Partial
		r.Failures = append(r.Failures, model.Failure{Object: name, Instrument: &v.ID, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	if v.At == nil {
		fail("quote_time", model.ErrNotCovered, model.ErrTimeUncertain)
	}
	// 保留可用报价，同时让仅检查错误链的批量查询停止后续分派。
	if v.Reason == "rate_limited" || v.Reason == "upstream_rate_limited" || v.RetryAfter != nil && *v.RetryAfter > 0 {
		fail("availability", model.ErrRateLimited, nil)
	}
	for _, f := range []struct {
		name  string
		val   *stock.ReportedValue
		price bool
	}{
		{"last", v.Fields.Last, true}, {"previous_close", v.Fields.PreviousClose, true},
		{"open", v.Fields.Open, true}, {"high", v.Fields.High, true}, {"low", v.Fields.Low, true},
		{"volume", v.Fields.Volume, false}, {"amount", v.Fields.Amount, false},
	} {
		switch {
		case f.val == nil || f.val.Number == nil:
			fail(f.name, model.ErrNotCovered, stock.ErrMissingQuote)
		case f.val.Number.Sign() < 0 || f.price && f.val.Number.Sign() == 0:
			fail(f.name, model.ErrData, model.ErrInvalidValue)
		case f.val.Unit == "":
			fail(f.name, model.ErrNotCovered, model.ErrUnitMismatch)
		}
	}
	return p, nil
}
