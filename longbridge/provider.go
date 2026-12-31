package longbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var (
	// ErrExpired 表示服务端明确报告令牌已过期。
	ErrExpired = errors.New("expired access token")
	// ErrPermission 表示缺少该标的的行情权限。
	ErrPermission = errors.New("missing quote entitlement")
	// ErrNoQuote 表示标的没有本次请求的行情。
	ErrNoQuote = errors.New("no quote for symbol")
)

// BusinessError 只保留数值业务码，HTTP 故障详情另用 *guanchao.HTTPError 提取。
type BusinessError struct {
	Code int
}

// Error 不包含上游错误原文。
func (e *BusinessError) Error() string { return fmt.Sprintf("longbridge business code %d", e.Code) }

func business(code int) error {
	kind := model.ErrProtocol
	var cause error
	switch code {
	case 301600:
		kind = model.ErrInvalidRequest
	case 301602, 500000:
		kind = model.ErrTransport
	case 301603:
		kind, cause = model.ErrNotCovered, ErrNoQuote
	case 301604:
		kind, cause = model.ErrUnauthorized, ErrPermission
	case 301606, 429001, 429002:
		kind = model.ErrRateLimited
	case 301607:
		kind = model.ErrQuota
	case 401003:
		kind, cause = model.ErrUnauthorized, ErrExpired
	case 403205, 403308:
		kind = model.ErrUnauthorized
	}
	return model.NewError(kind, errors.Join(&BusinessError{Code: code}, cause))
}

// Location 在进程内定位失败页、记录和字段。页和记录从 1 开始，0 表示整页。
type Location struct {
	Page, Row int
	Field     string
	cause     error
}

// Error 不包含请求、响应、凭据或游标。
func (e *Location) Error() string {
	return fmt.Sprintf("longbridge page=%d row=%d field=%s", e.Page, e.Row, e.Field)
}

// Unwrap 保留标准错误分类及安全诊断。
func (e *Location) Unwrap() error { return e.cause }

type dateRequest struct {
	Start string `json:"start_date"`
	End   string `json:"end_date"`
}

type historyRequest struct {
	Symbol  string      `json:"symbol"`
	Period  int         `json:"period"`
	Adjust  int         `json:"adjust_type"`
	Session int         `json:"trade_session"`
	Query   int         `json:"query_type"`
	Dates   dateRequest `json:"date_request"`
}

func window(dates model.DateRange, n, width int) (model.DateRange, error) {
	// 先限制页码再乘，日期域边界由 AddDays 校验。
	if n-1 > math.MaxInt/width {
		return model.DateRange{}, guanchao.ErrCursor
	}
	start, err := dates.Start.AddDays((n - 1) * width)
	if err != nil || start > dates.End {
		return model.DateRange{}, guanchao.ErrCursor
	}
	end, err := start.AddDays(width - 1)
	if err != nil || end > dates.End {
		end = dates.End
	}
	return model.DateRange{Start: start, End: end}, nil
}

func (p provider) fetch(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
	var page guanchao.Page[stock.DailyInput]
	ticker := symbol(q.ID)
	if ticker == "" {
		return page, model.ErrUnsupported
	}
	spec, ok := p.specs[q.ID]
	if !ok {
		return page, model.NewError(model.ErrUnsupported, ErrUnits)
	}
	if !spec.FinalDates.Contains(q.Dates.Start) || !spec.FinalDates.Contains(q.Dates.End) {
		return page, model.ErrNotCovered
	}
	today, err := model.DateAt(time.Now(), zone)
	if err != nil || q.Dates.End > today {
		return page, model.ErrNotCovered
	}
	n, err := guanchao.PageNumber(cursor)
	if err != nil {
		return page, err
	}
	dates, err := window(q.Dates, n, p.days)
	if err != nil {
		return page, model.NewError(model.ErrInvalidRequest, err)
	}
	compact := func(d model.Date) string { return strings.ReplaceAll(string(d), "-", "") }
	payload, err := json.Marshal(historyRequest{
		Symbol: ticker, Period: 1000, Adjust: 0, Session: 0, Query: 2, Dates: dateRequest{Start: compact(dates.Start), End: compact(dates.End)},
	})
	if err != nil {
		return page, model.ErrInvalidRequest
	}
	// 本次请求只发送一次，避免先按 HTTP 状态重试、后发现实际是额度或权限错误。
	resp, transportErr := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{
		Method: http.MethodPost, URL: p.url, ContentType: "application/json", RequireAuth: true, Body: payload,
	})
	page.Result.Meta = meta(q.Dates)
	collected, _ := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if resp.StatusCode != 0 {
		page.Result.Meta.Collected = &collected
	}
	page.Info.Number = n
	failure := func(field string, err error) (guanchao.Page[stock.DailyInput], error) {
		page.Result.Completeness = model.Failed
		remaining := model.DateRange{Start: dates.Start, End: q.Dates.End}
		page.Result.Failures = []model.Failure{failed(q.ID, remaining, n, 0, field, err)}
		return page, nil
	}
	root, parseErr := object(resp.Body)
	var code *int
	hasCode := parseErr == nil && json.Unmarshal(root["code"], &code) == nil && code != nil
	if transportErr != nil {
		if hasCode && *code != 0 {
			transportErr = errors.Join(transportErr, business(*code))
		}
		return failure("http", transportErr)
	}
	if !hasCode {
		return failure("code", model.ErrProtocol)
	}
	if *code != 0 {
		return failure("business", business(*code))
	}
	data, err := object(root["data"])
	if err != nil {
		return failure("data", err)
	}
	if field, err := checkEcho(data); err != nil {
		return failure(field, err)
	}
	var actual string
	if json.Unmarshal(data["symbol"], &actual) != nil || actual != ticker {
		return failure("symbol", model.ErrProtocol)
	}
	rows, err := candles(data["candlesticks"])
	if err != nil {
		return failure("candlesticks", err)
	}
	page.Result.Completeness = model.Complete
	seen := make(map[model.Date]bool)
	for i, raw := range rows {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[stock.DailyInput]{}, err
		}
		row, obs, field, err := parseRow(raw, spec, dates)
		if err != nil {
			affected := dates
			if dates.Contains(obs.Date) {
				affected = model.DateRange{Start: obs.Date, End: obs.Date}
			}
			page.Result.Failures = append(page.Result.Failures, failed(q.ID, affected, n, i+1, field, err))
			continue
		}
		seen[row.Date] = true
		provenance := meta(dates)
		provenance.Collected = &collected
		page.Result.Records = append(page.Result.Records, model.Record[stock.DailyInput]{Value: row, Meta: &provenance})
		if p.observe != nil {
			obs.Page, obs.Row = n, i+1
			p.observe(obs)
		}
	}
	if len(page.Result.Failures) > 0 {
		page.Result.Completeness = model.Partial
		if len(page.Result.Records) == 0 {
			page.Result.Completeness = model.Failed
		}
	}
	// 先判断当前远端窗口的条数上限，再向公共分页器说明是否还有下一段本地日期。
	page, err = stock.LimitDailyPage(page, limit, len(seen) == limit)
	if err != nil {
		return page, err
	}
	if len(page.Result.Failures) == 1 && errors.Is(page.Result.Failures[0].Err, stock.ErrSourceLimit) {
		page.Result.Failures[0] = failed(q.ID, dates, n, 0, "source_limit", model.NewError(model.ErrNotCovered, stock.ErrSourceLimit))
	}
	if dates.End < q.Dates.End {
		if page.Result.Completeness == model.Complete {
			page.Info.More = true
		} else {
			start, _ := dates.End.AddDays(1)
			page.Result.Failures = append(page.Result.Failures, failed(q.ID, model.DateRange{Start: start, End: q.Dates.End}, n+1, 0, "unread", model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)))
		}
	}
	return page, nil
}

func meta(dates model.DateRange) model.Provenance {
	return model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &dates}}
}

func failed(id model.InstrumentID, dates model.DateRange, page, row int, field string, cause error) model.Failure {
	kind := model.ErrProtocol
	var specific model.ErrorKind
	if errors.As(cause, &specific) {
		kind = specific
	}
	return model.Failure{Instrument: &id, Object: field, Coverage: meta(dates).Coverage,
		Err: model.NewError(kind, &Location{Page: page, Row: row, Field: field, cause: cause})}
}

func candles(raw []byte) ([]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('[') {
		return nil, model.ErrProtocol
	}
	var rows []json.RawMessage
	for d.More() {
		if len(rows) == limit {
			return nil, model.ErrProtocol
		}
		var row json.RawMessage
		if d.Decode(&row) != nil {
			return nil, model.ErrParse
		}
		rows = append(rows, row)
	}
	return rows, nil
}
